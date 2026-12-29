package control

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func mailPath(aid string) string { return "/api/v1/hosting-accounts/" + aid + "/mail-domains" }

func mailResult(t *testing.T, w *httptest.ResponseRecorder) MailDomain {
	t.Helper()
	return integrationJSON[struct {
		Domain MailDomain `json:"mail_domain"`
	}](t, w).Domain
}

func mailReady(f *integrationFixture, name string) string {
	f.t.Helper()
	aid, _ := f.create(name)
	f.step(f.successWorker())
	// Every verification in this file must explicitly supply its DNS answers.
	f.admin = (&Server{Store: f.store, Role: "admin", LookupTXT: func(context.Context, string) ([]string, error) {
		f.t.Error("unexpected DNS lookup")
		return nil, &net.DNSError{IsNotFound: true}
	}}).Handler()
	return aid
}

func mailCreate(f *integrationFixture, aid, hostname string) MailDomain {
	f.t.Helper()
	return mailResult(f.t, f.request(f.admin, "POST", mailPath(aid), f.root, id("mail_create_"), fmt.Sprintf(`{"hostname":%q}`, hostname), 201))
}

func mailChange(f *integrationFixture, aid string, d MailDomain, action string) MailDomain {
	f.t.Helper()
	method, path := "POST", mailPath(aid)+"/"+d.ID+"/"+action
	if action == "revoke" {
		method, path = "DELETE", mailPath(aid)+"/"+d.ID
	}
	return mailResult(f.t, f.request(f.admin, method, path, f.root, id("mail_change_"), fmt.Sprintf(`{"expected_revision":%d}`, d.Revision), 200))
}

func mailStored(f *integrationFixture, mid string) MailDomain {
	f.t.Helper()
	d, err := scanMailDomain(f.store.DB.QueryRowContext(f.ctx, `SELECT `+mailDomainColumns+mailDomainFrom+`WHERE m.id=$1`, mid))
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

func mailDNS(f *integrationFixture, lookup func(context.Context, string) ([]string, error)) {
	f.admin = (&Server{Store: f.store, Role: "admin", LookupTXT: lookup}).Handler()
}

func mailAssertCleared(t *testing.T, d MailDomain, state string) {
	t.Helper()
	if d.State != state || d.OwnershipVerified || d.VerifiedAt != nil || d.VerificationExpiresAt != nil {
		t.Fatalf("proof not cleared: %+v", d)
	}
	if state == "revoked" && (d.Challenge != nil || d.ChallengeValid) {
		t.Fatalf("revoked challenge exposed: %+v", d)
	}
}

func TestIntegrationMailDomainProofLifecycle(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailproof")
	before := time.Now()
	d := mailCreate(f, aid, "MAILPROOF.example.com")
	if d.ID == "" || d.DomainID == "" || d.Hostname != "mailproof.example.com" || d.Revision != 1 || !d.DomainPresent || !d.ChallengeValid {
		t.Fatalf("created: %+v", d)
	}
	mailAssertCleared(t, d, "pending")
	if d.Challenge == nil || d.Challenge.Name != "_hosting-native-mail.mailproof.example.com" {
		t.Fatalf("challenge: %+v", d.Challenge)
	}
	nonce := strings.TrimPrefix(d.Challenge.Value, "hosting-native-mail=")
	if raw, err := hex.DecodeString(nonce); err != nil || len(raw) != 32 || nonce != strings.ToLower(nonce) {
		t.Fatalf("invalid public nonce: %q", nonce)
	}
	if delta := d.Challenge.ExpiresAt.Sub(before); delta < 24*time.Hour-time.Second || delta > 24*time.Hour+10*time.Second {
		t.Fatalf("challenge lifetime: %v", delta)
	}
	old := d.Challenge.Value
	mailDNS(f, func(ctx context.Context, name string) ([]string, error) {
		if name != d.Challenge.Name {
			t.Errorf("lookup name=%q", name)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > 3*time.Second {
			t.Errorf("DNS deadline=%v present=%v", deadline, ok)
		}
		return []string{"unrelated", d.Challenge.Value}, nil
	})
	d = mailChange(f, aid, d, "verify")
	if d.State != "verified" || d.Revision != 2 || !d.OwnershipVerified || d.VerifiedAt == nil || d.VerificationExpiresAt == nil {
		t.Fatalf("verified: %+v", d)
	}
	if delta := d.VerificationExpiresAt.Sub(*d.VerifiedAt); delta < 7*24*time.Hour-time.Second || delta > 7*24*time.Hour+time.Second {
		t.Fatalf("proof lifetime: %v", delta)
	}
	d = mailChange(f, aid, d, "challenge")
	mailAssertCleared(t, d, "pending")
	if d.Revision != 3 || d.Challenge == nil || d.Challenge.Value == old || !d.ChallengeValid {
		t.Fatalf("rotation: %+v", d)
	}
	mailDNS(f, func(context.Context, string) ([]string, error) { return []string{old}, nil })
	w := f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/verify", f.root, "old-nonce-proof", `{"expected_revision":3}`, 409)
	assertPlanProblem(t, w, "dns_not_verified")
	if got := mailStored(f, d.ID); !reflect.DeepEqual(got, d) {
		t.Fatalf("old nonce changed record: %+v", got)
	}
	mailDNS(f, func(context.Context, string) ([]string, error) { return []string{d.Challenge.Value}, nil })
	d = mailChange(f, aid, d, "verify")
	d = mailChange(f, aid, d, "revoke")
	mailAssertCleared(t, d, "revoked")
	if d.Revision != 5 || f.count(`SELECT count(*) FROM hosting_mail_domains WHERE id=$1 AND challenge_value='' AND challenge_expires_at<=clock_timestamp()`, d.ID) != 1 {
		t.Fatal("revocation retained nonce or wrong revision")
	}
	if f.count(`SELECT count(*) FROM jobs WHERE account_id=$1`, aid) != 1 {
		t.Fatal("mail mutations enqueued agent jobs")
	}
}

func TestIntegrationMailDomainDNSFailuresAreRetryable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		records func(string) []string
		err     error
		status  int
		code    string
	}{
		{"empty", func(string) []string { return nil }, nil, 409, "dns_not_verified"},
		{"substring", func(v string) []string { return []string{"prefix" + v, v + "suffix", " " + v, strings.ToUpper(v)} }, nil, 409, "dns_not_verified"},
		{"nxdomain", nil, &net.DNSError{Err: "no such host", IsNotFound: true}, 409, "dns_not_verified"},
		{"resolver", nil, &net.DNSError{Err: "timeout", IsTimeout: true}, 503, "dns_unavailable"},
		{"other", nil, fmt.Errorf("resolver offline"), 503, "dns_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newIntegrationFixture(t)
			aid := mailReady(f, "mailretry")
			d := mailCreate(f, aid, "mailretry.example.com")
			mailDNS(f, func(context.Context, string) ([]string, error) {
				if tc.records != nil {
					return tc.records(d.Challenge.Value), tc.err
				}
				return nil, tc.err
			})
			path, body := mailPath(aid)+"/"+d.ID+"/verify", `{"expected_revision":1}`
			audit := f.count(`SELECT count(*) FROM audit`)
			assertPlanProblem(t, f.request(f.admin, "POST", path, f.root, "retry-dns-key", body, tc.status), tc.code)
			if !reflect.DeepEqual(mailStored(f, d.ID), d) || f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key='retry-dns-key'`) != 0 || f.count(`SELECT count(*) FROM audit`) != audit {
				t.Fatal("failed DNS consumed key, changed record or wrote audit")
			}
			mailDNS(f, func(context.Context, string) ([]string, error) { return []string{d.Challenge.Value}, nil })
			got := mailResult(t, f.request(f.admin, "POST", path, f.root, "retry-dns-key", body, 200))
			if !got.OwnershipVerified || got.Revision != 2 {
				t.Fatalf("retry: %+v", got)
			}
		})
	}
}

func TestIntegrationMailDomainDNSContextCancellation(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailtimeout")
	d := mailCreate(f, aid, "mailtimeout.example.com")
	var lookupContext context.Context
	mailDNS(f, func(ctx context.Context, _ string) ([]string, error) {
		lookupContext = ctx
		<-ctx.Done()
		return nil, ctx.Err()
	})
	start := time.Now()
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/verify", f.root, "dns-timeout-key", `{"expected_revision":1}`, 503), "dns_unavailable")
	if elapsed := time.Since(start); elapsed < 2500*time.Millisecond || elapsed > 6*time.Second {
		t.Fatalf("DNS timeout elapsed=%v", elapsed)
	}
	if lookupContext == nil || lookupContext.Err() != context.DeadlineExceeded || !reflect.DeepEqual(mailStored(f, d.ID), d) {
		t.Fatal("timeout did not cancel DNS or changed domain")
	}
	if f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key='dns-timeout-key'`) != 0 {
		t.Fatal("timeout consumed key")
	}
}

func TestIntegrationMailDomainAuthorization(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailscope")
	bid := mailReady(f, "mailother")
	d := mailCreate(f, aid, "mailscope.example.com")
	bound := f.key([]string{"hosting.read"}, aid)
	reader := f.key([]string{"hosting.read"}, "")
	manager := f.key([]string{"hosting.mail_domains"}, "")
	wrong := f.key([]string{"plans.read"}, "")
	for _, h := range []http.Handler{f.admin, f.user} {
		out := integrationJSON[struct {
			Data         []MailDomain    `json:"data"`
			Capabilities map[string]bool `json:"capabilities"`
			Limits       map[string]int  `json:"limits"`
		}](t, f.request(h, "GET", mailPath(aid), bound, "", "", 200))
		if len(out.Data) != 1 || out.Data[0].ID != d.ID || !out.Capabilities["domain_ownership_verification"] || out.Capabilities["mailboxes"] || out.Capabilities["delivery"] || out.Capabilities["sending"] || out.Limits["max_domains"] != 20 || out.Limits["max_records"] != 40 || out.Limits["challenge_hours"] != 24 || out.Limits["proof_days"] != 7 {
			t.Fatalf("list: %+v", out)
		}
		f.request(h, "GET", mailPath(bid), bound, "", "", 404)
		f.request(h, "GET", mailPath(aid), "", "", "", 401)
	}
	f.request(f.admin, "GET", mailPath(aid), reader, "", "", 200)
	f.request(f.admin, "GET", mailPath(aid), manager, "", "", 403)
	f.exec(`UPDATE api_keys SET scopes='["hosting.read","hosting.mail_domains"]' WHERE secret_hash=$1`, hash(bound))
	for _, op := range []struct{ method, path, body string }{
		{"POST", mailPath(aid), `{"hostname":"mailscope.example.com"}`},
		{"POST", mailPath(aid) + "/" + d.ID + "/challenge", `{"expected_revision":1}`},
		{"POST", mailPath(aid) + "/" + d.ID + "/verify", `{"expected_revision":1}`},
		{"DELETE", mailPath(aid) + "/" + d.ID, `{"expected_revision":1}`},
	} {
		f.request(f.admin, op.method, op.path, "", "auth-missing", op.body, 401)
		for _, token := range []string{reader, wrong, bound} {
			f.request(f.admin, op.method, op.path, token, "scope-denied", op.body, 403)
		}
		userStatus := 404
		if op.path == mailPath(aid) {
			userStatus = 405
		}
		f.request(f.user, op.method, op.path, bound, "user-no-write", op.body, userStatus)
		f.request(f.user, op.method, op.path, manager, "global-no-user", op.body, 403)
		for _, remote := range []string{"203.0.113.1:1234", "[2001:db8::1]:1234"} {
			integrationStatus(t, integrationRequest(f.admin, op.method, op.path, manager, "ip-denied-mail", op.body, remote), 403)
		}
	}
	for _, suffix := range []string{"/challenge", "/verify", ""} {
		method := "POST"
		if suffix == "" {
			method = "DELETE"
		}
		f.request(f.admin, method, mailPath(bid)+"/"+d.ID+suffix, manager, id("cross_mail_"), `{"expected_revision":1}`, 404)
	}
	got := mailResult(t, f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/challenge", manager, "manager-rotate", `{"expected_revision":1}`, 200))
	if got.Revision != 2 {
		t.Fatal(got)
	}
}

func TestIntegrationMailDomainOwnershipAndValidation(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailowner")
	mailReady(f, "foreignmail")
	// Seed genuine website alias bindings, including the DNS TXT-name boundary.
	boundary := strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 40)
	for _, host := range []string{"alias.example.com", "absent.example.com", boundary, boundary + "e"} {
		f.exec(`INSERT INTO hosting_domains(id,account_id,hostname,kind,state) VALUES($1,$2,$3,'alias',$4)`, id("dom_"), aid, host, map[bool]string{true: "absent", false: "present"}[host == "absent.example.com"])
	}
	for _, host := range []string{"unbound.example.com", "foreignmail.example.com", "absent.example.com", "*.example.com", "127.0.0.1", "example.com.", "https://example.com", "example.com:25", "máil.example.com", boundary + "e"} {
		body := fmt.Sprintf(`{"hostname":%q}`, host)
		assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid), f.root, id("bad_mail_"), body, 400), "invalid_domain")
	}
	for _, body := range []string{`{`, `{"hostname":"alias.example.com","extra":true}`, `{"hostname":"alias.example.com"} {}`} {
		f.request(f.admin, "POST", mailPath(aid), f.root, id("json_mail_"), body, 400)
	}
	for _, key := range []string{"", "short", strings.Repeat("x", 129)} {
		f.request(f.admin, "POST", mailPath(aid), f.root, key, `{"hostname":"alias.example.com"}`, 400)
	}
	if f.count(`SELECT count(*) FROM hosting_mail_domains`) != 0 || f.count(`SELECT count(*) FROM plan_idempotency`) != 0 {
		t.Fatal("validation changed records or ledger")
	}
	d := mailCreate(f, aid, boundary)
	if len(d.Challenge.Name) != 253 {
		t.Fatalf("TXT boundary=%d", len(d.Challenge.Name))
	}
	mailCreate(f, aid, "alias.example.com")
	f.request(f.admin, "POST", mailPath(aid), f.root, "duplicate-mail-domain", `{"hostname":"alias.example.com"}`, 409)
	for _, body := range []string{`{}`, `{"expected_revision":0}`, `{"expected_revision":-1}`, `{"expected_revision":1,"extra":true}`} {
		f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/challenge", f.root, id("bad_revision_"), body, 400)
	}
}

func TestIntegrationMailDomainExpiryAndPresence(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailexpiry")
	d := mailCreate(f, aid, "mailexpiry.example.com")
	f.exec(`UPDATE hosting_mail_domains SET challenge_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, d.ID)
	d = mailStored(f, d.ID)
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/verify", f.root, "expired-proof-key", `{"expected_revision":1}`, 409), "challenge_expired")
	if !reflect.DeepEqual(mailStored(f, d.ID), d) || f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key='expired-proof-key'`) != 0 {
		t.Fatal("expired challenge changed state or consumed key")
	}
	d = mailChange(f, aid, d, "challenge")
	mailDNS(f, func(context.Context, string) ([]string, error) { return []string{d.Challenge.Value}, nil })
	d = mailChange(f, aid, d, "verify")
	f.exec(`UPDATE hosting_mail_domains SET verified_at=clock_timestamp()-interval '8 days',verification_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, d.ID)
	list := func() MailDomain {
		out := integrationJSON[struct {
			Data []MailDomain `json:"data"`
		}](t, f.request(f.admin, "GET", mailPath(aid), f.root, "", "", 200))
		if len(out.Data) != 1 {
			t.Fatal(out)
		}
		return out.Data[0]
	}
	if got := list(); got.OwnershipVerified || got.State != "verified" || !got.DomainPresent {
		t.Fatalf("expired proof: %+v", got)
	}
	d = mailChange(f, aid, d, "verify")
	f.exec(`UPDATE hosting_domains SET state='absent' WHERE id=$1`, d.DomainID)
	d = list()
	if d.OwnershipVerified || d.DomainPresent || d.ChallengeValid {
		t.Fatalf("absent binding: %+v", d)
	}
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/challenge", f.root, "absent-challenge", fmt.Sprintf(`{"expected_revision":%d}`, d.Revision), 409), "domain_absent")
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/verify", f.root, "absent-verify-key", fmt.Sprintf(`{"expected_revision":%d}`, d.Revision), 409), "challenge_expired")
	mailAssertCleared(t, mailChange(f, aid, d, "revoke"), "revoked")
}

func TestIntegrationMailDomainLifecycleGates(t *testing.T) {
	for _, state := range []string{"failed", "suspended", "busy", "deleting", "deleted"} {
		t.Run(state, func(t *testing.T) {
			f := newIntegrationFixture(t)
			aid := mailReady(f, "mailgate")
			d := mailCreate(f, aid, "mailgate.example.com")
			switch state {
			case "suspended":
				f.exec(`UPDATE accounts SET restrictions='["admin_suspended"]' WHERE id=$1`, aid)
			case "busy":
				f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/reconcile", f.root, "busy-mail-account", `{}`, 202)
			default:
				f.exec(`UPDATE accounts SET lifecycle=$2 WHERE id=$1`, aid, state)
			}
			beforeDenied := mailStored(f, d.ID)
			f.request(f.admin, "POST", mailPath(aid), f.root, "gate-mail-create", `{"hostname":"mailgate.example.com"}`, 409)
			f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/verify", f.root, "gate-mail-verify", `{"expected_revision":1}`, 409)
			if state == "failed" || state == "suspended" {
				d = mailChange(f, aid, d, "challenge")
				mailAssertCleared(t, mailChange(f, aid, d, "revoke"), "revoked")
			} else {
				f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/challenge", f.root, "gate-mail-rotate", `{"expected_revision":1}`, 409)
				f.request(f.admin, "DELETE", mailPath(aid)+"/"+d.ID, f.root, "gate-mail-revoke", `{"expected_revision":1}`, 409)
				if !reflect.DeepEqual(mailStored(f, d.ID), beforeDenied) {
					t.Fatal("blocked operation changed record")
				}
			}
			if state == "deleting" {
				f.request(f.admin, "GET", mailPath(aid), f.root, "", "", 409)
			}
			if state == "deleted" {
				f.request(f.admin, "GET", mailPath(aid), f.root, "", "", 404)
			}
		})
	}
}

func TestIntegrationMailDomainIdempotencyAndNamespaces(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailreplay")
	body := `{"hostname":"mailreplay.example.com"}`
	first := f.request(f.admin, "POST", mailPath(aid), f.root, "mail-replay-create", body, 201)
	d := mailResult(t, first)
	for _, action := range []string{"challenge", "verify", "revoke"} {
		if action == "verify" {
			mailDNS(f, func(context.Context, string) ([]string, error) { return []string{d.Challenge.Value}, nil })
		}
		method, path := "POST", mailPath(aid)+"/"+d.ID+"/"+action
		if action == "revoke" {
			method, path = "DELETE", mailPath(aid)+"/"+d.ID
		}
		key, raw := id("mail_replay_"), fmt.Sprintf(`{"expected_revision":%d}`, d.Revision)
		w := f.request(f.admin, method, path, f.root, key, raw, 200)
		d = mailResult(t, w)
		if replay := f.request(f.admin, method, path, f.root, key, raw, 200); replay.Body.String() != w.Body.String() {
			t.Fatal("mutation replay changed canonical response")
		}
		assertPlanProblem(t, f.request(f.admin, method, path, f.root, key, raw+" ", 409), "idempotency_conflict")
	}
	if replay := f.request(f.admin, "POST", mailPath(aid), f.root, "mail-replay-create", body, 201); replay.Body.String() != first.Body.String() {
		t.Fatal("create replay returned current state")
	}
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid), f.root, "mail-replay-create", body+" ", 409), "idempotency_conflict")
	p := testPlan()
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/plans", f.root, "mail-replay-create", planBody(p, 0), 409), "idempotency_conflict")
	f.request(f.admin, "POST", "/api/v1/plans", f.root, "plan-before-mail", planBody(p, 0), 201)
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid), f.root, "plan-before-mail", body, 409), "idempotency_conflict")
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid), f.root, "create-mailreplay", body, 409), "idempotency_conflict")
	assertPlanProblem(t, f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/reconcile", f.root, "mail-replay-create", `{}`, 409), "idempotency_conflict")
	if f.count(`SELECT count(*) FROM hosting_mail_domains`) != 1 || f.count(`SELECT count(*) FROM jobs`) != 1 || f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key LIKE 'mail%'`) != 4 {
		t.Fatal("replay/conflict had side effects")
	}
}

func TestIntegrationMailDomainConcurrentRevision(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailrace")
	d := mailCreate(f, aid, "mailrace.example.com")
	const n = 5
	responses := make([]*httptest.ResponseRecorder, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range responses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			responses[i] = integrationRequest(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/challenge", f.root, fmt.Sprintf("mail-race-%d", i), `{"expected_revision":1}`, "127.0.0.1:12345")
		}(i)
	}
	close(start)
	wg.Wait()
	winners := 0
	for _, w := range responses {
		if w.Code == 200 {
			winners++
			if got := mailResult(t, w); got.Revision != 2 || got.Challenge.Value == d.Challenge.Value {
				t.Fatal(got)
			}
		} else {
			integrationStatus(t, w, 409)
			assertPlanProblem(t, w, "revision_conflict")
		}
	}
	if winners != 1 || mailStored(f, d.ID).Revision != 2 || f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key LIKE 'mail-race-%'`) != 1 {
		t.Fatalf("revision winners=%d", winners)
	}
}

func TestIntegrationMailDomainAliasDeletionGuard(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailalias")
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/domains", f.root, "add-mail-alias", `{"hostname":"mailaliasextra.example.com"}`, 202)
	f.step(f.successWorker())
	d := mailCreate(f, aid, "mailaliasextra.example.com")
	path := "/api/v1/hosting-accounts/" + aid + "/domains/" + d.DomainID
	for _, verified := range []bool{false, true} {
		if verified {
			mailDNS(f, func(context.Context, string) ([]string, error) { return []string{d.Challenge.Value}, nil })
			d = mailChange(f, aid, d, "verify")
		}
		assertPlanProblem(t, f.request(f.admin, "DELETE", path, f.root, "delete-mail-alias", `{}`, 409), "mail_domain_exists")
	}
	if f.count(`SELECT count(*) FROM idempotency WHERE request_key='delete-mail-alias'`) != 0 || f.count(`SELECT count(*) FROM hosting_domains WHERE id=$1 AND state='present'`, d.DomainID) != 1 {
		t.Fatal("blocked deletion changed binding or consumed key")
	}
	d = mailChange(f, aid, d, "revoke")
	f.request(f.admin, "DELETE", path, f.root, "delete-mail-alias", `{}`, 202)
	f.step(f.successWorker())
	if got := mailStored(f, d.ID); got.DomainPresent || got.State != "revoked" {
		t.Fatalf("deleted alias: %+v", got)
	}
}

func TestIntegrationMailDomainAccountDeleteLeaseGuard(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "maildelete")
	d := mailCreate(f, aid, "maildelete.example.com")
	mailDNS(f, func(context.Context, string) ([]string, error) { return []string{d.Challenge.Value}, nil })
	d = mailChange(f, aid, d, "verify")
	w := f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "delete-mail-hosting", `{}`, 202)
	jid := integrationJSON[map[string]string](t, w)["job_id"]
	pendingDeletion := mailStored(f, d.ID)
	if pendingDeletion.OwnershipVerified || pendingDeletion.ChallengeValid {
		t.Fatal("deleting account still authorizes DNS proof")
	}
	f.exec(`UPDATE jobs SET status='running',attempts=2,lease_until=now()+interval '1 minute' WHERE id=$1`, jid)
	worker := f.successWorker()
	if err := worker.complete(f.ctx, Job{ID: jid, AccountID: aid, Operation: "delete", Attempts: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mailStored(f, d.ID), pendingDeletion) || f.count(`SELECT count(*) FROM accounts WHERE id=$1 AND lifecycle='deleting'`, aid) != 1 {
		t.Fatal("stale callback revoked proof or deleted account")
	}
	f.exec(`UPDATE jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, jid)
	f.step(worker)
	f.state(aid, jid, "deleted", "succeeded", 3)
	got := mailStored(f, d.ID)
	mailAssertCleared(t, got, "revoked")
	if got.DomainPresent || got.Revision != d.Revision+1 || f.count(`SELECT count(*) FROM hosting_mail_domains WHERE id=$1 AND challenge_value=''`, d.ID) != 1 {
		t.Fatalf("deletion retained metadata: %+v", got)
	}
	if err := worker.complete(f.ctx, Job{ID: jid, AccountID: aid, Operation: "delete", Attempts: 3}, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mailStored(f, d.ID), got) {
		t.Fatal("duplicate completion changed revoked record")
	}
}

func TestIntegrationMailDomainCapacity(t *testing.T) {
	for _, total := range []int{20, 40} {
		t.Run(fmt.Sprint(total), func(t *testing.T) {
			f := newIntegrationFixture(t)
			aid := mailReady(f, "mailcapacity")
			// All records reference owned website bindings; retired aliases model historical records.
			for i := 0; i < total; i++ {
				did := id("dom_")
				host := fmt.Sprintf("capacity%d.example.com", i)
				domainState, mailState, value := "present", "pending", "hosting-native-mail="+secret()
				if total == 40 {
					domainState, mailState, value = "absent", "revoked", ""
				}
				f.exec(`INSERT INTO hosting_domains(id,account_id,hostname,kind,state) VALUES($1,$2,$3,'alias',$4)`, did, aid, host, domainState)
				f.exec(`INSERT INTO hosting_mail_domains(id,account_id,domain_id,state,challenge_value,challenge_expires_at) VALUES($1,$2,$3,$4,$5,clock_timestamp()+interval '24 hours')`, id("maildom_"), aid, did, mailState, value)
			}
			assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid), f.root, "mail-capacity-key", `{"hostname":"mailcapacity.example.com"}`, 409), "capacity_exhausted")
			if f.count(`SELECT count(*) FROM hosting_mail_domains WHERE account_id=$1`, aid) != total || f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key='mail-capacity-key'`) != 0 {
				t.Fatal("capacity rejection changed records or consumed key")
			}
			if total == 20 {
				var mid string
				if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id FROM hosting_mail_domains WHERE account_id=$1 LIMIT 1`, aid).Scan(&mid); err != nil {
					t.Fatal(err)
				}
				mailChange(f, aid, mailStored(f, mid), "revoke")
				f.request(f.admin, "POST", mailPath(aid), f.root, "mail-capacity-key", `{"hostname":"mailcapacity.example.com"}`, 201)
				if f.count(`SELECT count(*) FROM hosting_mail_domains WHERE account_id=$1 AND state<>'revoked'`, aid) != 20 {
					t.Fatal("revocation did not free active capacity")
				}
			}
		})
	}
}

func TestIntegrationMailDomainReactivationCountsCapacity(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailrestore")
	d := mailCreate(f, aid, "mailrestore.example.com")
	d = mailChange(f, aid, d, "revoke")
	for i := 0; i < 20; i++ {
		did := id("dom_")
		f.exec(`INSERT INTO hosting_domains(id,account_id,hostname,kind) VALUES($1,$2,$3,'alias')`, did, aid, fmt.Sprintf("restore%d.example.com", i))
		f.exec(`INSERT INTO hosting_mail_domains(id,account_id,domain_id,challenge_value,challenge_expires_at) VALUES($1,$2,$3,$4,clock_timestamp()+interval '24 hours')`, id("maildom_"), aid, did, "hosting-native-mail="+secret())
	}
	path := mailPath(aid) + "/" + d.ID + "/challenge"
	body := fmt.Sprintf(`{"expected_revision":%d}`, d.Revision)
	assertPlanProblem(t, f.request(f.admin, "POST", path, f.root, "restore-capacity", body, 409), "capacity_exhausted")
	if !reflect.DeepEqual(mailStored(f, d.ID), d) {
		t.Fatal("rejected reactivation changed tombstone")
	}
	var other string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT id FROM hosting_mail_domains WHERE account_id=$1 AND state<>'revoked' LIMIT 1`, aid).Scan(&other); err != nil {
		t.Fatal(err)
	}
	mailChange(f, aid, mailStored(f, other), "revoke")
	restored := mailResult(t, f.request(f.admin, "POST", path, f.root, "restore-capacity", body, 200))
	if restored.State != "pending" || !restored.ChallengeValid || restored.Revision != d.Revision+1 {
		t.Fatal("revoked record was not restored with a fresh challenge")
	}
}

func TestIntegrationMailDomainExpiryDuringLookup(t *testing.T) {
	f := newIntegrationFixture(t)
	aid := mailReady(f, "mailraceexpiry")
	d := mailCreate(f, aid, "mailraceexpiry.example.com")
	f.exec(`UPDATE hosting_mail_domains SET challenge_expires_at=clock_timestamp()+interval '400 milliseconds' WHERE id=$1`, d.ID)
	mailDNS(f, func(context.Context, string) ([]string, error) {
		time.Sleep(600 * time.Millisecond)
		return []string{d.Challenge.Value}, nil
	})
	assertPlanProblem(t, f.request(f.admin, "POST", mailPath(aid)+"/"+d.ID+"/verify", f.root, "expires-in-flight", `{"expected_revision":1}`, 409), "challenge_expired")
	got := mailStored(f, d.ID)
	if got.State != "pending" || got.Revision != 1 || got.OwnershipVerified || got.ChallengeValid || got.VerifiedAt != nil {
		t.Fatal("expired in-flight challenge granted proof")
	}
}
