package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const rotationReservedRows = `(id='bootstrap' OR id ~ '^boot_[a-f0-9]{24}$')`

func rotationStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("HTTP status = %d, want %d (credential-bearing response omitted)", w.Code, want)
	}
}

func rotationField(t *testing.T, w *httptest.ResponseRecorder, field string) string {
	t.Helper()
	var fields map[string]json.RawMessage
	if json.Unmarshal(w.Body.Bytes(), &fields) != nil {
		t.Fatal("invalid JSON response (body omitted)")
	}
	var value string
	if json.Unmarshal(fields[field], &value) != nil || value == "" {
		t.Fatal("missing response field (body omitted)")
	}
	return value
}

func rotationRequest(t *testing.T, h http.Handler, method, path, key, body string, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := integrationRequest(h, method, path, key, "", body, "127.0.0.1:12345")
	rotationStatus(t, w, want)
	return w
}

func rotationMint(t *testing.T, f *integrationFixture, role, account, key string) string {
	t.Helper()
	path := "/api/v1/admin/login-links"
	if role == "user" {
		path = "/api/v1/hosting-accounts/" + account + "/login-links"
	}
	w := rotationRequest(t, f.admin, "POST", path, key, `{}`, 201)
	return rotationField(t, w, "login_token")
}

func rotationCookie(t *testing.T, w *httptest.ResponseRecorder, role string) *http.Cookie {
	t.Helper()
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != cookieName(role) || len(cookies[0].Value) != 64 {
		t.Fatal("missing or invalid role cookie (credential omitted)")
	}
	return cookies[0]
}

func rotationLogin(t *testing.T, f *integrationFixture, key string) *http.Cookie {
	t.Helper()
	w := browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/login", browserAdminOrigin, "", browserIntegrationPayload("api_key", key), nil)
	rotationStatus(t, w, 200)
	return rotationCookie(t, w, "admin")
}

func rotationSnapshot(t *testing.T, f *integrationFixture) []string {
	t.Helper()
	var snapshot []string
	for _, table := range []string{"api_keys", "sessions", "login_tokens", "audit"} {
		var rows string
		query := `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text FROM ` + table + ` t`
		if err := f.store.DB.QueryRowContext(f.ctx, query).Scan(&rows); err != nil {
			t.Fatal("cannot snapshot rotation state")
		}
		snapshot = append(snapshot, rows)
	}
	return snapshot
}

func rotationUnchanged(t *testing.T, f *integrationFixture, before []string) {
	t.Helper()
	if !reflect.DeepEqual(before, rotationSnapshot(t, f)) {
		t.Fatal("rejected or replayed operation mutated credentials, derived credentials, or audit")
	}
}

func rotationAssertResult(t *testing.T, result BootstrapRotation, previous string, replayed bool) {
	t.Helper()
	if !regexp.MustCompile(`^boot_[a-f0-9]{24}$`).MatchString(result.KeyID) || result.PreviousKeyID != previous || result.Replayed != replayed {
		t.Fatal("incorrect rotation identity or replay indicator")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal("cannot encode rotation result")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(encoded, &fields) != nil || len(fields) != 3 || string(fields["key_id"]) != `"`+result.KeyID+`"` || string(fields["previous_key_id"]) != `"`+previous+`"` || string(fields["replayed"]) != map[bool]string{true: "true", false: "false"}[replayed] {
		t.Fatal("rotation JSON must contain only key_id, previous_key_id, and replayed")
	}
}

func TestIntegrationBootstrapRotationCredentialsAndReplay(t *testing.T) {
	f := newIntegrationFixture(t)
	account, _ := f.create("rotation")
	unrelated := f.key([]string{"*"}, "")
	unrelatedCookie := rotationLogin(t, f, unrelated)
	unrelatedToken := rotationMint(t, f, "user", account, unrelated)
	adminCookie := rotationLogin(t, f, f.root)
	adminToken := rotationMint(t, f, "admin", "", f.root)
	userToken := rotationMint(t, f, "user", account, f.root)
	w := browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", userToken), nil)
	rotationStatus(t, w, 200)
	userCookie := rotationCookie(t, w, "user")
	bearerToken := rotationMint(t, f, "user", account, f.root)
	w = rotationRequest(t, f.user, "POST", "/api/v1/sessions/exchange", "", browserIntegrationPayload("token", bearerToken), 201)
	bearer := rotationField(t, w, "access_token")
	pendingUser := rotationMint(t, f, "user", account, f.root)
	// An admin Bearer session is not accepted by auth, but must still be purged.
	f.exec(`INSERT INTO sessions(secret_hash,role,expires_at,source_key_id,scopes) VALUES($1,'admin',now()+interval '30 minutes','bootstrap','["*"]')`, hash(secret()))
	if f.count(`SELECT count(*) FROM sessions WHERE source_key_id='bootstrap'`) != 4 {
		t.Fatal("rotation fixture did not create every session variant")
	}
	newKey := secret()
	result, err := f.store.RotateBootstrap(f.ctx, f.root, newKey)
	if err != nil {
		t.Fatal("bootstrap rotation failed")
	}
	rotationAssertResult(t, result, "bootstrap", false)
	if f.count(`SELECT count(*) FROM api_keys WHERE `+rotationReservedRows) != 2 ||
		f.count(`SELECT count(*) FROM api_keys WHERE id=$1 AND secret_hash=$2 AND account_id IS NULL AND scopes='["*"]'::jsonb AND cidrs @> '["127.0.0.0/8","::1/128"]'::jsonb AND jsonb_array_length(cidrs)=2 AND expires_at IS NULL AND revoked_at IS NULL`, result.KeyID, hash(newKey)) != 1 ||
		f.count(`SELECT count(*) FROM api_keys old JOIN api_keys fresh ON old.revoked_at=fresh.created_at WHERE old.id='bootstrap' AND old.secret_hash=$1 AND fresh.id=$2`, hash(f.root), result.KeyID) != 1 {
		t.Fatal("rotation did not preserve history and exact bootstrap policy with a shared rotation timestamp")
	}
	if f.count(`SELECT count(*) FROM audit WHERE actor='operator' AND action=$1`, "bootstrap.rotate:bootstrap:"+result.KeyID) != 1 {
		t.Fatal("missing operator rotation audit")
	}
	if f.count(`SELECT count(*) FROM sessions WHERE source_key_id='bootstrap'`) != 0 || f.count(`SELECT count(*) FROM login_tokens WHERE source_key_id='bootstrap'`) != 0 {
		t.Fatal("rotation retained old-source sessions or login tokens")
	}
	rotationRequest(t, f.admin, "GET", "/api/v1/hosting-accounts", f.root, "", 401)
	rotationRequest(t, f.admin, "GET", "/api/v1/hosting-accounts", newKey, "", 200)
	rotationRequest(t, f.user, "GET", "/api/v1/me", bearer, "", 401)
	for _, tc := range []struct {
		h      http.Handler
		origin string
		cookie *http.Cookie
	}{
		{f.admin, browserAdminOrigin, adminCookie},
		{f.user, browserUserOrigin, userCookie},
	} {
		rotationStatus(t, browserIntegrationRequest(tc.h, "GET", tc.origin+"/api/v1/browser/session", tc.origin, "", "", tc.cookie), 401)
	}
	rotationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/login", browserAdminOrigin, "", browserIntegrationPayload("api_key", f.root), nil), 401)
	rotationStatus(t, browserIntegrationRequest(f.admin, "POST", browserAdminOrigin+"/api/v1/browser/exchange", browserAdminOrigin, "", browserIntegrationPayload("token", adminToken), nil), 401)
	rotationStatus(t, browserIntegrationRequest(f.user, "POST", browserUserOrigin+"/api/v1/browser/exchange", browserUserOrigin, "", browserIntegrationPayload("token", pendingUser), nil), 401)
	rotationRequest(t, f.user, "POST", "/api/v1/sessions/exchange", "", browserIntegrationPayload("token", pendingUser), 401)
	rotationRequest(t, f.admin, "GET", "/api/v1/hosting-accounts", unrelated, "", 200)
	rotationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", unrelatedCookie), 200)
	if f.count(`SELECT count(*) FROM login_tokens WHERE secret_hash=$1 AND consumed_at IS NULL`, hash(unrelatedToken)) != 1 {
		t.Fatal("rotation deleted unrelated login token")
	}
	before := rotationSnapshot(t, f)
	if f.store.Bootstrap(f.ctx, newKey) != nil {
		t.Fatal("startup rejected rotated key")
	}
	if f.store.Bootstrap(f.ctx, f.root) == nil {
		t.Fatal("startup accepted retired key")
	}
	rotationUnchanged(t, f, before)
	newCookie := rotationLogin(t, f, newKey)
	rotationMint(t, f, "admin", "", newKey)
	before = rotationSnapshot(t, f)
	replay, err := f.store.RotateBootstrap(f.ctx, f.root, newKey)
	if err != nil {
		t.Fatal("identical rotation retry failed")
	}
	rotationAssertResult(t, replay, "bootstrap", true)
	if replay.KeyID != result.KeyID {
		t.Fatal("retry changed rotation identity")
	}
	rotationUnchanged(t, f, before)
	rotationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", newCookie), 200)
	for _, pair := range [][2]string{{secret(), newKey}, {f.root, secret()}, {newKey, newKey}} {
		if _, err := f.store.RotateBootstrap(f.ctx, pair[0], pair[1]); err == nil {
			t.Fatal("invalid rotation retry succeeded")
		}
		rotationUnchanged(t, f, before)
	}
	secondKey := secret()
	second, err := f.store.RotateBootstrap(f.ctx, newKey, secondKey)
	if err != nil {
		t.Fatal("second bootstrap rotation failed")
	}
	rotationAssertResult(t, second, result.KeyID, false)
	if second.KeyID == result.KeyID || f.store.Bootstrap(f.ctx, secondKey) != nil || f.store.Bootstrap(f.ctx, newKey) == nil {
		t.Fatal("rotation chain did not advance the active identity")
	}
	before = rotationSnapshot(t, f)
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, newKey); err == nil {
		t.Fatal("obsolete retry succeeded after a subsequent rotation")
	}
	rotationUnchanged(t, f, before)
}

func TestIntegrationBootstrapRotationInvalidInputIsAtomic(t *testing.T) {
	f := newIntegrationFixture(t)
	rotationLogin(t, f, f.root)
	rotationMint(t, f, "admin", "", f.root)
	for _, tc := range []struct{ name, current, next string }{
		{"wrong_current", secret(), secret()},
		{"same", f.root, f.root},
		{"empty_new", f.root, ""},
		{"short_new", f.root, strings.Repeat("a", 63)},
		{"long_new", f.root, strings.Repeat("a", 65)},
		{"uppercase_new", f.root, strings.Repeat("A", 64)},
		{"nonhex_new", f.root, strings.Repeat("g", 64)},
		{"space_new", f.root, strings.Repeat("a", 63) + " "},
		{"newline_new", f.root, strings.Repeat("a", 63) + "\n"},
		{"short_current", strings.Repeat("a", 47), secret()},
		{"control_current", strings.Repeat("a", 48) + "\n", secret()},
		{"delete_current", strings.Repeat("a", 48) + "\x7f", secret()},
		{"unicode_current", strings.Repeat("a", 48) + "é", secret()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := rotationSnapshot(t, f)
			if _, err := f.store.RotateBootstrap(f.ctx, tc.current, tc.next); err == nil {
				t.Fatal("invalid rotation input succeeded")
			}
			rotationUnchanged(t, f, before)
		})
	}
}

func TestIntegrationBootstrapRotationLegacyPrintableCurrent(t *testing.T) {
	for _, current := range []string{strings.Repeat("!", 48), " " + strings.Repeat("~", 70) + " "} {
		f := newIntegrationFixture(t)
		f.exec(`UPDATE api_keys SET secret_hash=$1 WHERE id='bootstrap'`, hash(current))
		if f.store.Bootstrap(f.ctx, current) != nil {
			t.Fatal("startup rejected legacy printable ASCII key")
		}
		if _, err := f.store.RotateBootstrap(f.ctx, current, secret()); err != nil {
			t.Fatal("rotation rejected legacy printable ASCII current key")
		}
	}
}

func TestIntegrationBootstrapRotationRejectsMalformedMatchingCurrent(t *testing.T) {
	for _, tc := range []struct{ name, current string }{
		{"short", strings.Repeat("a", 47)},
		{"control", strings.Repeat("a", 48) + "\n"},
		{"delete", strings.Repeat("a", 48) + "\x7f"},
		{"unicode", strings.Repeat("a", 48) + "é"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newIntegrationFixture(t)
			f.exec(`UPDATE api_keys SET secret_hash=$1 WHERE id='bootstrap'`, hash(tc.current))
			before := rotationSnapshot(t, f)
			if _, err := f.store.RotateBootstrap(f.ctx, tc.current, secret()); err == nil {
				t.Fatal("rotation accepted a malformed current key despite its matching hash")
			}
			rotationUnchanged(t, f, before)
		})
	}
}

func TestIntegrationBootstrapRotationConcurrentWinner(t *testing.T) {
	f := newIntegrationFixture(t)
	keys := []string{secret(), secret(), secret(), secret()}
	results := make([]BootstrapRotation, len(keys))
	errs := make([]error, len(keys))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range keys {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = f.store.RotateBootstrap(f.ctx, f.root, keys[i])
		}(i)
	}
	close(start)
	wg.Wait()
	winner := -1
	for i, err := range errs {
		if err == nil {
			if winner != -1 {
				t.Fatal("multiple different rotations succeeded")
			}
			winner = i
			rotationAssertResult(t, results[i], "bootstrap", false)
		}
	}
	if winner < 0 || f.count(`SELECT count(*) FROM api_keys WHERE `+rotationReservedRows) != 2 || f.count(`SELECT count(*) FROM api_keys WHERE `+rotationReservedRows+` AND revoked_at IS NULL`) != 1 || f.count(`SELECT count(*) FROM audit WHERE action LIKE 'bootstrap.rotate:%'`) != 1 {
		t.Fatal("concurrent rotation did not commit exactly one transition")
	}
	for i, key := range keys {
		want := 401
		if i == winner {
			want = 200
		}
		rotationRequest(t, f.admin, "GET", "/api/v1/hosting-accounts", key, "", want)
	}
}

func TestIntegrationBootstrapStatusAndInitialization(t *testing.T) {
	f := newIntegrationFixture(t)
	status, err := f.store.BootstrapStatus(f.ctx)
	if err != nil || !status.Initialized || status.KeyID != "bootstrap" || status.CreatedAt == nil {
		t.Fatal("initialized bootstrap status is incomplete")
	}
	var created time.Time
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT created_at FROM api_keys WHERE id='bootstrap'`).Scan(&created); err != nil || !created.Equal(*status.CreatedAt) {
		t.Fatal("status creation time does not match stored identity")
	}
	typ := reflect.TypeOf(status)
	if typ.NumField() != 3 {
		t.Fatal("bootstrap status must expose only initialization, identity, and creation time")
	}
	f.exec(`DELETE FROM api_keys WHERE id='bootstrap'`)
	status, err = f.store.BootstrapStatus(f.ctx)
	if err != nil || status.Initialized || status.KeyID != "" || status.CreatedAt != nil {
		t.Fatal("empty store status is not uninitialized")
	}
	before := rotationSnapshot(t, f)
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, secret()); err == nil {
		t.Fatal("rotation initialized an empty store")
	}
	rotationUnchanged(t, f, before)
	if f.store.Bootstrap(f.ctx, f.root) != nil || f.count(`SELECT count(*) FROM api_keys WHERE id='bootstrap' AND revoked_at IS NULL`) != 1 {
		t.Fatal("empty reserved history did not initialize bootstrap")
	}
	before = rotationSnapshot(t, f)
	if f.store.Bootstrap(f.ctx, f.root) != nil {
		t.Fatal("idempotent startup rejected original key")
	}
	rotationUnchanged(t, f, before)
	newKey := secret()
	result, err := f.store.RotateBootstrap(f.ctx, f.root, newKey)
	if err != nil {
		t.Fatal("rotation failed")
	}
	status, err = f.store.BootstrapStatus(f.ctx)
	if err != nil || !status.Initialized || status.KeyID != result.KeyID || status.CreatedAt == nil {
		t.Fatal("status did not follow rotated identity")
	}
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT created_at FROM api_keys WHERE id=$1`, result.KeyID).Scan(&created); err != nil || !created.Equal(*status.CreatedAt) {
		t.Fatal("rotated status creation time is incorrect")
	}
}

func TestIntegrationBootstrapRejectsInvalidReservedState(t *testing.T) {
	for _, state := range []string{"revoked", "expires", "scopes", "extra_scope", "cidrs", "extra_cidr", "duplicate_cidr", "account", "multiple", "rotated_history_only"} {
		t.Run(state, func(t *testing.T) {
			f := newIntegrationFixture(t)
			switch state {
			case "revoked":
				f.exec(`UPDATE api_keys SET revoked_at=now() WHERE id='bootstrap'`)
			case "expires":
				f.exec(`UPDATE api_keys SET expires_at=now()+interval '1 day' WHERE id='bootstrap'`)
			case "scopes":
				f.exec(`UPDATE api_keys SET scopes='["hosting.read"]' WHERE id='bootstrap'`)
			case "extra_scope":
				f.exec(`UPDATE api_keys SET scopes='["*","hosting.read"]' WHERE id='bootstrap'`)
			case "cidrs":
				f.exec(`UPDATE api_keys SET cidrs='["127.0.0.0/8"]' WHERE id='bootstrap'`)
			case "extra_cidr":
				f.exec(`UPDATE api_keys SET cidrs='["127.0.0.0/8","::1/128","0.0.0.0/0"]' WHERE id='bootstrap'`)
			case "duplicate_cidr":
				f.exec(`UPDATE api_keys SET cidrs='["127.0.0.0/8","127.0.0.0/8"]' WHERE id='bootstrap'`)
			case "account":
				account, _ := f.create("boundrotation")
				f.exec(`UPDATE api_keys SET account_id=$1 WHERE id='bootstrap'`, account)
			case "multiple":
				f.exec(`INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs) SELECT $1,'reserved duplicate',$2,scopes,cidrs FROM api_keys WHERE id='bootstrap'`, "boot_"+secret()[:24], hash(secret()))
			case "rotated_history_only":
				f.exec(`UPDATE api_keys SET id=$1,revoked_at=now() WHERE id='bootstrap'`, "boot_"+secret()[:24])
			}
			before := rotationSnapshot(t, f)
			for _, key := range []string{f.root, secret()} {
				if f.store.Bootstrap(f.ctx, key) == nil {
					t.Fatal("startup accepted invalid reserved state or recreated a retired identity")
				}
				rotationUnchanged(t, f, before)
			}
			if _, err := f.store.RotateBootstrap(f.ctx, f.root, secret()); err == nil {
				t.Fatal("rotation accepted invalid reserved state")
			}
			rotationUnchanged(t, f, before)
		})
	}
}

func TestIntegrationBootstrapRotationReplayRequiresTimestampProof(t *testing.T) {
	f := newIntegrationFixture(t)
	next := secret()
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, next); err != nil {
		t.Fatal("rotation failed")
	}
	f.exec(`UPDATE api_keys SET revoked_at=revoked_at-interval '1 second' WHERE id='bootstrap'`)
	before := rotationSnapshot(t, f)
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, next); err == nil {
		t.Fatal("retry accepted unrelated revocation timestamp")
	}
	rotationUnchanged(t, f, before)
}

func TestIntegrationBootstrapRotationAuditFailureRollsBack(t *testing.T) {
	f := newIntegrationFixture(t)
	rotationLogin(t, f, f.root)
	rotationMint(t, f, "admin", "", f.root)
	f.exec(`CREATE FUNCTION reject_rotation_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action LIKE 'bootstrap.rotate:%' THEN RAISE EXCEPTION 'test audit failure'; END IF; RETURN NEW; END $$`)
	f.exec(`CREATE TRIGGER reject_rotation_audit BEFORE INSERT ON audit FOR EACH ROW EXECUTE FUNCTION reject_rotation_audit()`)
	before := rotationSnapshot(t, f)
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, secret()); err == nil {
		t.Fatal("rotation succeeded despite rejected audit insertion")
	}
	rotationUnchanged(t, f, before)
	rotationRequest(t, f.admin, "GET", "/api/v1/hosting-accounts", f.root, "", 200)
}

func TestIntegrationBootstrapOperationsUseSharedAdvisoryLock(t *testing.T) {
	for _, operation := range []string{"startup", "rotation"} {
		t.Run(operation, func(t *testing.T) {
			f := newIntegrationFixture(t)
			tx, err := f.store.DB.BeginTx(f.ctx, nil)
			if err != nil {
				t.Fatal("cannot begin advisory lock transaction")
			}
			defer tx.Rollback()
			if _, err := tx.ExecContext(f.ctx, `SELECT pg_advisory_xact_lock(20870009)`); err != nil {
				t.Fatal("cannot hold bootstrap advisory lock")
			}
			ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if operation == "startup" {
					done <- f.store.Bootstrap(ctx, f.root)
				} else {
					_, err := f.store.RotateBootstrap(ctx, f.root, secret())
					done <- err
				}
			}()
			waiting := false
			for !waiting {
				select {
				case <-done:
					t.Fatal("bootstrap operation bypassed the shared advisory lock")
				case <-ctx.Done():
					t.Fatal("bootstrap operation did not wait for the specified advisory lock")
				default:
				}
				if err := f.store.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE locktype='advisory' AND classid=0 AND objid=20870009 AND objsubid=1 AND NOT granted)`).Scan(&waiting); err != nil {
					t.Fatal("cannot inspect advisory lock wait")
				}
				if !waiting {
					time.Sleep(10 * time.Millisecond)
				}
			}
			if err := tx.Commit(); err != nil {
				t.Fatal("cannot release advisory lock")
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal("bootstrap operation failed after advisory lock release")
				}
			case <-ctx.Done():
				t.Fatal("bootstrap operation did not resume after advisory lock release")
			}
		})
	}
}

func TestIntegrationBootstrapReservedIdentityPattern(t *testing.T) {
	f := newIntegrationFixture(t)
	for _, keyID := range []string{"bootstrap_copy", "boot_" + strings.Repeat("a", 23), "boot_" + strings.Repeat("a", 25), "boot_" + strings.Repeat("A", 24), "boot_" + strings.Repeat("g", 24)} {
		f.exec(`INSERT INTO api_keys(id,name,secret_hash,scopes,cidrs) VALUES($1,'lookalike',$2,'["hosting.read"]','["127.0.0.0/8"]')`, keyID, hash(secret()))
	}
	if f.store.Bootstrap(f.ctx, f.root) != nil {
		t.Fatal("nonreserved lookalike identities prevented startup")
	}
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, secret()); err != nil {
		t.Fatal("nonreserved lookalike identities prevented rotation")
	}
	if f.count(`SELECT count(*) FROM api_keys WHERE name='lookalike' AND revoked_at IS NULL`) != 5 {
		t.Fatal("rotation changed nonreserved lookalike identities")
	}
}

func TestIntegrationBootstrapReservedAPIRevokeDenied(t *testing.T) {
	f := newIntegrationFixture(t)
	next := secret()
	result, err := f.store.RotateBootstrap(f.ctx, f.root, next)
	if err != nil {
		t.Fatal("rotation failed")
	}
	before := rotationSnapshot(t, f)
	for _, keyID := range []string{"bootstrap", result.KeyID} {
		rotationRequest(t, f.admin, "DELETE", "/api/v1/api-keys/"+keyID, next, "", 400)
		rotationUnchanged(t, f, before)
	}
}

func TestIntegrationBootstrapRotationLateIssuedCredentialsDenied(t *testing.T) {
	f := newIntegrationFixture(t)
	account, _ := f.create("lateissuer")
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, secret()); err != nil {
		t.Fatal("rotation failed")
	}
	for _, role := range []string{"admin", "user"} {
		for _, browser := range []bool{false, true} {
			var bound any
			h, origin, path := f.admin, browserAdminOrigin, "/api/v1/hosting-accounts"
			if role == "user" {
				bound = account
				h, origin, path = f.user, browserUserOrigin, "/api/v1/me"
			}
			access := secret()
			f.exec(`INSERT INTO sessions(secret_hash,account_id,role,expires_at,source_key_id,scopes,browser,csrf_token) VALUES($1,$2,$3,now()+interval '30 minutes','bootstrap','["*"]',$4,$5)`, hash(access), bound, role, browser, secret())
			if browser {
				cookie := &http.Cookie{Name: cookieName(role), Value: access}
				rotationStatus(t, browserIntegrationRequest(h, "GET", origin+path, origin, "", "", cookie), 401)
			} else {
				rotationRequest(t, h, "GET", path, access, "", 401)
			}
			token := secret()
			f.exec(`INSERT INTO login_tokens(secret_hash,account_id,role,expires_at,source_key_id,scopes) VALUES($1,$2,$3,now()+interval '60 seconds','bootstrap','["*"]')`, hash(token), bound, role)
			before := f.count(`SELECT count(*) FROM sessions`)
			body := browserIntegrationPayload("token", token)
			if browser {
				w := browserIntegrationRequest(h, "POST", origin+"/api/v1/browser/exchange", origin, "", body, nil)
				rotationStatus(t, w, 401)
				if len(w.Result().Cookies()) != 0 {
					t.Fatal("revoked late issuer received a browser cookie")
				}
			} else {
				rotationRequest(t, h, "POST", "/api/v1/sessions/exchange", "", body, 401)
			}
			if f.count(`SELECT count(*) FROM sessions`) != before || f.count(`SELECT count(*) FROM login_tokens WHERE secret_hash=$1 AND consumed_at IS NULL`, hash(token)) != 1 {
				t.Fatal("rejected late token issued a session or consumed the token")
			}
		}
	}
}
