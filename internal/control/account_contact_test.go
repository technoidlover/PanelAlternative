package control

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestAccountContactEmailPolicy(t *testing.T) {
	maxEmail := strings.Repeat("a", 64) + "@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)
	for _, email := range []string{"a@localhost", "owner@example.com", "Mixed+Tag@Example.COM", maxEmail} {
		if !validContactEmail(email) {
			t.Errorf("rejected valid contact %q", email)
		}
	}
	for _, email := range []string{"", "plain", "a@@example.com", "Name <a@example.com>", "<a@example.com>", "a@example.com (comment)", " a@example.com", "a@example.com ", `"a b"@example.com`, "a\t@example.com", "a\x00@example.com", "a\x7f@example.com", "é@example.com", "a@例子.com", maxEmail + "a"} {
		if validContactEmail(email) {
			t.Errorf("accepted invalid contact %q", email)
		}
	}
}

func contactFixture(t *testing.T) (*integrationFixture, string, string) {
	t.Helper()
	f := newIntegrationFixture(t)
	aid, _ := f.create("contactone")
	f.step(f.successWorker())
	return f, aid, "/api/v1/hosting-accounts/" + aid + "/contact"
}

func contactBody(email, expected string) string {
	b, _ := json.Marshal(map[string]string{"email": email, "expected_email": expected})
	return string(b)
}

func contactResponse(t *testing.T, w *httptest.ResponseRecorder, aid, email string) {
	t.Helper()
	integrationStatus(t, w, 200)
	got := integrationJSON[map[string]string](t, w)
	if !reflect.DeepEqual(got, map[string]string{"account_id": aid, "email": email}) {
		t.Fatalf("contact response = %v", got)
	}
}

func contactError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	integrationStatus(t, w, status)
	if got := integrationJSON[map[string]string](t, w)["code"]; got != code {
		t.Fatalf("error code = %q, want %q: %s", got, code, w.Body.String())
	}
}

func contactStoredEmail(t *testing.T, f *integrationFixture, aid string) string {
	t.Helper()
	var email string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT email FROM accounts WHERE id=$1`, aid).Scan(&email); err != nil {
		t.Fatal(err)
	}
	return email
}

// Compare every persisted field except the contact and its permitted ledger/audit writes.
func contactMetadataSnapshot(t *testing.T, f *integrationFixture) map[string]string {
	t.Helper()
	rows, err := f.store.DB.QueryContext(f.ctx, `SELECT tablename FROM pg_tables WHERE schemaname=current_schema() ORDER BY tablename`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string)
	for _, table := range tables {
		if table == "audit" || table == "plan_idempotency" {
			continue
		}
		expr := "to_jsonb(r)"
		if table == "accounts" {
			expr += " - 'email'"
		}
		query := `SELECT COALESCE(jsonb_agg(v ORDER BY v::text),'[]'::jsonb)::text FROM (SELECT ` + expr + ` AS v FROM ` + pgx.Identifier{table}.Sanitize() + ` r) snapshot`
		var value string
		if err := f.store.DB.QueryRowContext(f.ctx, query).Scan(&value); err != nil {
			t.Fatal(err)
		}
		out[table] = value
	}
	return out
}

func TestIntegrationAccountContactAuthorization(t *testing.T) {
	f, aid, ep := contactFixture(t)
	body := contactBody("new@example.com", "owner@example.com")
	f.request(f.admin, "PATCH", ep, "", "unauthenticated-contact", body, 401)
	f.request(f.admin, "PATCH", ep, f.key([]string{"hosting.read"}, ""), "read-only-contact", body, 403)
	// Simulate legacy/corrupt stored scopes; the key-creation API forbids these bound grants.
	boundKey := func(account, scope string) string {
		key := f.key([]string{"hosting.read"}, account)
		scopes, err := json.Marshal([]string{scope})
		if err != nil {
			t.Fatal(err)
		}
		f.exec(`UPDATE api_keys SET scopes=$1::jsonb WHERE secret_hash=$2`, string(scopes), hash(key))
		return key
	}
	ownModify := boundKey(aid, "hosting.modify")
	f.request(f.admin, "PATCH", ep, ownModify, "own-scoped-contact", body, 403)
	f.request(f.admin, "PATCH", ep, boundKey(aid, "*"), "own-wildcard-contact", body, 403)
	other, _ := f.create("contacttwo")
	f.step(f.successWorker())
	f.request(f.admin, "PATCH", ep, boundKey(other, "hosting.modify"), "other-scoped-contact", body, 403)
	w := integrationRequest(f.user, "PATCH", ep, ownModify, "user-contact-denied", body, "127.0.0.1:12345")
	if w.Code != 404 && w.Code != 405 {
		t.Fatalf("contact route available on user handler: %d %s", w.Code, w.Body.String())
	}
	if contactStoredEmail(t, f, aid) != "owner@example.com" || f.count(`SELECT count(*) FROM audit WHERE action='hosting.contact.update'`) != 0 {
		t.Fatal("denied request changed contact or audit")
	}
	global := f.key([]string{"hosting.modify"}, "")
	contactResponse(t, f.request(f.admin, "PATCH", ep, global, "global-contact-allowed", body, 200), aid, "new@example.com")
}

func TestIntegrationAccountContactStrictValidation(t *testing.T) {
	f, aid, ep := contactFixture(t)
	before := contactMetadataSnapshot(t, f)
	valid := contactBody("new@example.com", "owner@example.com")
	cases := []struct{ name, body string }{
		{"empty_body", ""}, {"empty_object", `{}`}, {"null_object", `null`}, {"array", `[]`},
		{"missing_email", `{"expected_email":"owner@example.com"}`},
		{"missing_expected", `{"email":"new@example.com"}`},
		{"null_email", `{"email":null,"expected_email":"owner@example.com"}`},
		{"null_expected", `{"email":"new@example.com","expected_email":null}`},
		{"number_email", `{"email":1,"expected_email":"owner@example.com"}`},
		{"number_expected", `{"email":"new@example.com","expected_email":1}`},
		{"object_email", `{"email":{},"expected_email":"owner@example.com"}`},
		{"array_expected", `{"email":"new@example.com","expected_email":[]}`},
		{"unknown_field", strings.TrimSuffix(valid, "}") + `,"extra":true}`},
		{"trailing_object", valid + `{}`}, {"trailing_null", valid + ` null`}, {"trailing_garbage", valid + `x`},
	}
	for _, email := range []string{"", "plain", "a@", "@example.com", "a@@example.com", "a@example.com,b@example.com", "Name <a@example.com>", "<a@example.com>", " a@example.com", "a@example.com ", "a b@example.com", `"a b"@example.com`, "a\t@example.com", "a@example.com\r\nBcc:b@example.com", "a\x00@example.com", "a\x7f@example.com", "é@example.com", "a@例子.com", strings.Repeat("a", 243) + "@example.com"} {
		cases = append(cases, struct{ name, body string }{"email_" + fmt.Sprint(len(cases)), contactBody(email, "owner@example.com")})
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := integrationRequest(f.admin, "PATCH", ep, f.root, fmt.Sprintf("invalid-contact-%d", i), tc.body, "127.0.0.1:12345")
			integrationStatus(t, w, 400)
		})
	}
	for _, key := range []string{"", "1234567", strings.Repeat("k", 129), strings.Repeat("é", 65)} {
		integrationStatus(t, integrationRequest(f.admin, "PATCH", ep, f.root, key, valid, "127.0.0.1:12345"), 400)
	}
	if contactStoredEmail(t, f, aid) != "owner@example.com" || f.count(`SELECT count(*) FROM plan_idempotency`) != 0 || f.count(`SELECT count(*) FROM audit WHERE action='hosting.contact.update'`) != 0 {
		t.Fatal("invalid request persisted a mutation")
	}
	if !reflect.DeepEqual(before, contactMetadataSnapshot(t, f)) {
		t.Fatal("validation changed unrelated state")
	}
	for i, key := range []string{"12345678", strings.Repeat("k", 128), strings.Repeat("é", 64)} {
		old := contactStoredEmail(t, f, aid)
		email := fmt.Sprintf("boundary%d@example.com", i)
		contactResponse(t, f.request(f.admin, "PATCH", ep, f.root, key, contactBody(email, old), 200), aid, email)
	}
}

func TestIntegrationAccountContactLegacyAndEmailBoundaries(t *testing.T) {
	f, aid, ep := contactFixture(t)
	legacy := " Legacy Owner <旧@example.com> "
	f.exec(`UPDATE accounts SET email=$1 WHERE id=$2`, legacy, aid)
	contactError(t, f.request(f.admin, "PATCH", ep, f.root, "legacy-exact-mismatch", contactBody("new@example.com", strings.TrimSpace(legacy)), 409), 409, "contact_conflict")
	maxEmail := strings.Repeat("a", 64) + "@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)
	if len(maxEmail) != 254 {
		t.Fatal("incorrect email boundary fixture")
	}
	contactResponse(t, f.request(f.admin, "PATCH", ep, f.root, "legacy-contact-replace", contactBody(maxEmail, legacy), 200), aid, maxEmail)
	contactResponse(t, f.request(f.admin, "PATCH", ep, f.root, "contact-preserve-case", contactBody("Mixed+Tag@Example.COM", maxEmail), 200), aid, "Mixed+Tag@Example.COM")
	// Empty legacy contacts are still exact strings, rather than missing fields.
	f.exec(`UPDATE accounts SET email='' WHERE id=$1`, aid)
	contactResponse(t, f.request(f.admin, "PATCH", ep, f.root, "empty-legacy-contact", contactBody("new@example.com", ""), 200), aid, "new@example.com")
}

func TestIntegrationAccountContactLifecycle(t *testing.T) {
	f, aid, ep := contactFixture(t)
	for _, state := range []string{"ready", "failed", "suspended", "provisioning", "deleting", "deleted"} {
		t.Run(state, func(t *testing.T) {
			lifecycle, restrictions := state, `[]`
			if state == "suspended" {
				lifecycle, restrictions = "ready", `["admin_suspended","billing_suspended"]`
			}
			f.exec(`UPDATE accounts SET email='owner@example.com',lifecycle=$1,restrictions=$2::jsonb WHERE id=$3`, lifecycle, restrictions, aid)
			before := contactMetadataSnapshot(t, f)
			w := integrationRequest(f.admin, "PATCH", ep, f.root, "contact-state-"+state, contactBody("new@example.com", "owner@example.com"), "127.0.0.1:12345")
			if state == "ready" || state == "failed" || state == "suspended" {
				contactResponse(t, w, aid, "new@example.com")
			} else {
				contactError(t, w, 409, "account_unavailable")
				if contactStoredEmail(t, f, aid) != "owner@example.com" {
					t.Fatal("unavailable account changed")
				}
			}
			if !reflect.DeepEqual(before, contactMetadataSnapshot(t, f)) {
				t.Fatal("contact changed lifecycle, generation, plan, restrictions, runtime, resources, jobs or sessions")
			}
		})
	}
	f.request(f.admin, "PATCH", "/api/v1/hosting-accounts/acc_missing/contact", f.root, "missing-contact-account", contactBody("new@example.com", "owner@example.com"), 404)
}

func TestIntegrationAccountContactReplayAndIsolation(t *testing.T) {
	f, aid, ep := contactFixture(t)
	other, _ := f.create("contacttwo")
	f.step(f.successWorker())
	key := f.key([]string{"hosting.modify", "panel.login"}, "")
	cookie, session := browserIntegrationLogin(t, f, key)
	f.exec(`UPDATE accounts SET plan_name='business',runtime='node',runtime_version='22',entrypoint='server.js',node_port=23456,node_generation=17,sftp_enabled=true,sftp_port=34567,restrictions='["billing_suspended"]'::jsonb WHERE id=$1`, aid)
	f.exec(`INSERT INTO hosting_databases(id,account_id,engine,name,database_name,db_user) VALUES('db_contact',$1,'postgresql','contactdb','native_contactdb','native_contactuser')`, aid)
	before := contactMetadataSnapshot(t, f)
	firstBody := contactBody("shared@example.com", "owner@example.com")
	first := f.request(f.admin, "PATCH", ep, key, "contact-first-change", firstBody, 200)
	contactResponse(t, first, aid, "shared@example.com")
	f.request(f.admin, "PATCH", "/api/v1/hosting-accounts/"+other+"/contact", key, "contact-other-change", firstBody, 200)
	if f.count(`SELECT count(*) FROM accounts WHERE email='shared@example.com'`) != 2 {
		t.Fatal("duplicate email across accounts was not preserved")
	}
	f.request(f.admin, "PATCH", ep, key, "contact-second-change", contactBody("later@example.com", "shared@example.com"), 200)
	replay := f.request(f.admin, "PATCH", ep, key, "contact-first-change", firstBody, 200)
	if replay.Body.String() != first.Body.String() || contactStoredEmail(t, f, aid) != "later@example.com" {
		t.Fatal("replay changed original response or clobbered newer email")
	}
	// Cookie and bearer authentication must resolve to the same API-key ledger identity.
	r := httptest.NewRequest("PATCH", browserAdminOrigin+ep, strings.NewReader(firstBody))
	r.RemoteAddr = "127.0.0.1:12345"
	r.AddCookie(cookie)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", browserAdminOrigin)
	r.Header.Set("X-CSRF-Token", session.CSRF)
	r.Header.Set("Idempotency-Key", "contact-first-change")
	w := httptest.NewRecorder()
	f.admin.ServeHTTP(w, r)
	contactResponse(t, w, aid, "shared@example.com")
	if contactStoredEmail(t, f, aid) != "later@example.com" {
		t.Fatal("cookie replay rewrote later contact")
	}
	contactError(t, f.request(f.admin, "PATCH", ep, key, "contact-first-change", contactBody("different@example.com", "owner@example.com"), 409), 409, "idempotency_conflict")
	contactError(t, f.request(f.admin, "PATCH", ep, key, "contact-stale-expected", firstBody, 409), 409, "contact_conflict")
	if f.count(`SELECT count(*) FROM audit WHERE action='hosting.contact.update'`) != 3 || f.count(`SELECT count(*) FROM plan_idempotency`) != 3 {
		t.Fatal("replay/conflict duplicated audit or ledger")
	}
	if !reflect.DeepEqual(before, contactMetadataSnapshot(t, f)) {
		t.Fatal("contact update changed unrelated persisted state")
	}
}

func TestIntegrationAccountContactCrossOperationIdempotency(t *testing.T) {
	f, aid, ep := contactFixture(t)
	body := contactBody("new@example.com", "owner@example.com")
	// The account creation job already owns create-contactone in the shared namespace.
	contactError(t, f.request(f.admin, "PATCH", ep, f.root, "create-contactone", body, 409), 409, "idempotency_conflict")
	f.request(f.admin, "PATCH", ep, f.root, "contact-before-job", body, 200)
	contactError(t, f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/suspend", f.root, "contact-before-job", `{"reason":"admin_suspended"}`, 409), 409, "idempotency_conflict")
	// A synchronous mutation must collide too, in both directions.
	passwordEP := "/api/v1/hosting-accounts/" + aid + "/panel-password"
	passwordBody := `{"expected_revision":0,"password":"` + testPanelPassword + `"}`
	contactError(t, f.request(f.admin, "POST", passwordEP, f.root, "contact-before-job", passwordBody, 409), 409, "idempotency_conflict")
	f.request(f.admin, "POST", passwordEP, f.root, "password-before-contact", passwordBody, 200)
	contactError(t, f.request(f.admin, "PATCH", ep, f.root, "password-before-contact", contactBody("later@example.com", "new@example.com"), 409), 409, "idempotency_conflict")
}

func TestIntegrationAccountContactCASRace(t *testing.T) {
	f, aid, ep := contactFixture(t)
	before := contactMetadataSnapshot(t, f)
	start := make(chan struct{})
	var wg sync.WaitGroup
	responses := make([]*httptest.ResponseRecorder, 2)
	emails := []string{"winner-a@example.com", "winner-b@example.com"}
	for i := range responses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			responses[i] = integrationRequest(f.admin, "PATCH", ep, f.root, fmt.Sprintf("contact-race-%d", i), contactBody(emails[i], "owner@example.com"), "127.0.0.1:12345")
		}(i)
	}
	close(start)
	wg.Wait()
	winners := 0
	for i, w := range responses {
		if w.Code == 200 {
			winners++
			contactResponse(t, w, aid, emails[i])
			if contactStoredEmail(t, f, aid) != emails[i] {
				t.Fatal("database does not contain winner's email")
			}
		} else {
			contactError(t, w, 409, "contact_conflict")
		}
	}
	if winners != 1 || f.count(`SELECT count(*) FROM audit WHERE action='hosting.contact.update'`) != 1 || f.count(`SELECT count(*) FROM plan_idempotency`) != 1 {
		t.Fatalf("CAS race winners=%d; want one mutation, audit and ledger entry", winners)
	}
	if !reflect.DeepEqual(before, contactMetadataSnapshot(t, f)) {
		t.Fatal("CAS race changed unrelated persisted state")
	}
}

func TestIntegrationAccountContactAtomicRollback(t *testing.T) {
	for _, table := range []string{"plan_idempotency", "audit"} {
		t.Run(table, func(t *testing.T) {
			f, aid, ep := contactFixture(t)
			before := contactMetadataSnapshot(t, f)
			auditBefore := f.count(`SELECT count(*) FROM audit`)
			f.exec(`CREATE FUNCTION contact_reject_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected contact write failure'; END $$`)
			condition := `NEW.request_key='contact-rollback-retry'`
			if table == "audit" {
				condition = `NEW.action='hosting.contact.update'`
			}
			f.exec(`CREATE TRIGGER contact_write_failure BEFORE INSERT ON ` + pgx.Identifier{table}.Sanitize() + ` FOR EACH ROW WHEN (` + condition + `) EXECUTE FUNCTION contact_reject_write()`)
			body := contactBody("new@example.com", "owner@example.com")
			f.request(f.admin, "PATCH", ep, f.root, "contact-rollback-retry", body, 500)
			if contactStoredEmail(t, f, aid) != "owner@example.com" || f.count(`SELECT count(*) FROM plan_idempotency`) != 0 || f.count(`SELECT count(*) FROM audit`) != auditBefore {
				t.Fatal("failed ledger/audit insertion committed a partial contact mutation")
			}
			if !reflect.DeepEqual(before, contactMetadataSnapshot(t, f)) {
				t.Fatal("failed contact mutation changed unrelated persisted state")
			}
			f.exec(`DROP TRIGGER contact_write_failure ON ` + pgx.Identifier{table}.Sanitize())
			contactResponse(t, f.request(f.admin, "PATCH", ep, f.root, "contact-rollback-retry", body, 200), aid, "new@example.com")
			if f.count(`SELECT count(*) FROM plan_idempotency`) != 1 || f.count(`SELECT count(*) FROM audit WHERE action='hosting.contact.update'`) != 1 {
				t.Fatal("rollback prevented a clean retry with the same idempotency key")
			}
		})
	}
}

func TestIntegrationAccountContactSerializedDeleteFence(t *testing.T) {
	f, aid, ep := contactFixture(t)
	tx, err := f.store.DB.BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var pid int
	if err := tx.QueryRowContext(f.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	// Hold the same account-row fence as deletion, without running host provisioning.
	if _, err := tx.ExecContext(f.ctx, `UPDATE accounts SET lifecycle='deleting' WHERE id=$1`, aid); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- integrationRequest(f.admin, "PATCH", ep, f.root, "contact-delete-fence", contactBody("new@example.com", "owner@example.com"), "127.0.0.1:12345")
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case w := <-done:
			t.Fatalf("contact returned before delete fence committed: %d %s", w.Code, w.Body.String())
		case <-deadline.C:
			t.Fatal("contact did not wait on the account-row delete fence")
		case <-ticker.C:
			if f.count(`SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, pid) == 0 {
				continue
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			select {
			case w := <-done:
				contactError(t, w, 409, "account_unavailable")
			case <-time.After(5 * time.Second):
				t.Fatal("contact did not finish after delete fence released")
			}
			if contactStoredEmail(t, f, aid) != "owner@example.com" || f.count(`SELECT count(*) FROM audit WHERE action='hosting.contact.update'`) != 0 || f.count(`SELECT count(*) FROM plan_idempotency`) != 0 {
				t.Fatal("contact crossed the serialized delete fence")
			}
			return
		}
	}
}

func TestIntegrationAccountContactCookieCSRFAndAdminPrincipal(t *testing.T) {
	f, aid, ep := contactFixture(t)
	if _, err := f.store.SetAdminUser(f.ctx, "contact_admin", testAdminPassword, 0); err != nil {
		t.Fatal(err)
	}
	login := adminLoginRequest(f, "contact_admin", testAdminPassword)
	integrationStatus(t, login, 200)
	cookie := browserIntegrationCookie(t, login, "admin", false)
	session := integrationJSON[browserIntegrationSession](t, login)
	body := contactBody("new@example.com", "owner@example.com")
	for _, tc := range []struct{ name, origin, csrf string }{
		{"missing_csrf", browserAdminOrigin, ""}, {"bad_csrf", browserAdminOrigin, "wrong"},
		{"missing_origin", "", session.CSRF}, {"wrong_origin", browserUserOrigin, session.CSRF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contactError(t, browserIntegrationRequest(f.admin, "PATCH", browserAdminOrigin+ep, tc.origin, tc.csrf, body, cookie), 403, "csrf_failed")
		})
	}
	before := contactMetadataSnapshot(t, f)
	contactResponse(t, browserIntegrationRequest(f.admin, "PATCH", browserAdminOrigin+ep, browserAdminOrigin, session.CSRF, body, cookie), aid, "new@example.com")
	if !reflect.DeepEqual(before, contactMetadataSnapshot(t, f)) {
		t.Fatal("admin-password contact mutation changed sessions or unrelated state")
	}
	if f.count(`SELECT count(*) FROM audit a JOIN sessions s ON s.source_key_id=a.actor WHERE s.secret_hash=$1 AND a.action='hosting.contact.update' AND a.account_id=$2`, hash(cookie.Value), aid) != 1 {
		t.Fatal("admin-password mutation did not use its backing API-key audit identity")
	}
	f.exec(`UPDATE api_keys SET revoked_at=now() WHERE id=(SELECT source_key_id FROM sessions WHERE secret_hash=$1)`, hash(cookie.Value))
	integrationStatus(t, browserIntegrationRequest(f.admin, "PATCH", browserAdminOrigin+ep, browserAdminOrigin, session.CSRF, body, cookie), 401)
	if contactStoredEmail(t, f, aid) != "new@example.com" {
		t.Fatal("revoked admin backing principal changed contact")
	}
}
