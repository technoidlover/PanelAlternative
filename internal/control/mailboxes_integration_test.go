package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func mailboxPath(aid string) string { return "/api/v1/hosting-accounts/" + aid + "/mailboxes" }
func mailboxProof(f *integrationFixture, name string) (string, MailDomain) {
	aid := mailReady(f, name)
	d := mailCreate(f, aid, name+".example.com")
	mailDNS(f, func(context.Context, string) ([]string, error) { return []string{d.Challenge.Value}, nil })
	d = mailChange(f, aid, d, "verify")
	return aid, d
}
func mailboxList(f *integrationFixture, aid string) []Mailbox {
	return integrationJSON[struct {
		Data []Mailbox `json:"data"`
	}](f.t, f.request(f.admin, "GET", mailboxPath(aid), f.root, "", "", 200)).Data
}
func TestIntegrationMailboxLifecycleAndSecrets(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, d := mailboxProof(f, "mailboxone")
	body := fmt.Sprintf(`{"mail_domain_id":%q,"local_part":"info","password":"Synthetic-password-123!"}`, d.ID)
	w := f.request(f.admin, "POST", mailboxPath(aid), f.root, "mailbox-create-1", body, 202)
	ack := integrationJSON[map[string]string](t, w)
	f.request(f.admin, "POST", mailboxPath(aid), f.root, "mailbox-create-1", body, 202)
	f.request(f.admin, "POST", mailboxPath(aid), f.root, "mailbox-create-1", strings.Replace(body, "123!", "456!", 1), 409)
	var fp, stored string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT fingerprint FROM idempotency WHERE request_key='mailbox-create-1'`).Scan(&fp); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fp, "hmac-sha256:") {
		t.Fatal("password request used unkeyed fingerprint")
	}
	list := mailboxList(f, aid)
	if len(list) != 1 || list[0].Address != "info@mailboxone.example.com" || !list[0].OwnershipVerified {
		t.Fatalf("mailbox list: %+v", list)
	}
	if strings.Contains(f.request(f.admin, "GET", mailboxPath(aid), f.root, "", "", 200).Body.String(), "ARGON2") {
		t.Fatal("password hash exposed")
	}
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT password_hash FROM hosting_mailboxes WHERE id=$1`, list[0].ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "{ARGON2ID}") {
		t.Fatal("password not hashed")
	}
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		var p struct {
			Mail *mailDesired `json:"mail"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
		}
		if p.Mail == nil || p.Mail.AccountID != aid || p.Mail.Generation < 2 || p.Mail.Port != 40000 || len(p.Mail.Mailboxes) != 1 || p.Mail.Mailboxes[0].PasswordHash != stored {
			t.Error("invalid native mailbox payload")
		}
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	f.step(worker)
	var state string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT status FROM jobs WHERE id=$1`, ack["job_id"]).Scan(&state); err != nil || state != "succeeded" {
		t.Fatal(state, err)
	}
	path := mailboxPath(aid) + "/" + list[0].ID
	f.request(f.admin, "POST", path+"/password", f.root, "mailbox-reset-1", `{"expected_revision":1,"password":"Another-password-123!"}`, 202)
	f.step(f.successWorker())
	f.request(f.admin, "DELETE", path, f.root, "mailbox-delete-stale", `{"expected_revision":1}`, 409)
	f.request(f.admin, "DELETE", path, f.root, "mailbox-delete-1", `{"expected_revision":2}`, 202)
	f.step(f.successWorker())
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT password_hash FROM hosting_mailboxes WHERE id=$1`, list[0].ID).Scan(&stored); err != nil || stored != "" {
		t.Fatal("deleted mailbox credential retained", err)
	}
	f.request(f.admin, "POST", mailboxPath(aid), f.root, "mailbox-duplicate-1", body, 409)
}

func TestIntegrationMailboxProofAndExpiryQueue(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, d := mailboxProof(f, "mailboxexpiry")
	body := fmt.Sprintf(`{"mail_domain_id":%q,"local_part":"info","password":"Synthetic-password-123!"}`, d.ID)
	f.request(f.admin, "POST", mailboxPath(aid), f.root, "mailbox-expiry-create", body, 202)
	f.step(f.successWorker())
	var due *time.Time
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT mail_next_expiry FROM accounts WHERE id=$1`, aid).Scan(&due); err != nil || due == nil {
		t.Fatal("expiry not scheduled", err)
	}
	before, err := f.store.mailDesired(f.ctx, Account{ID: aid}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.DB.ExecContext(f.ctx, `UPDATE accounts SET mail_next_expiry=clock_timestamp()-interval '1 second' WHERE id=$1`, aid); err != nil {
		t.Fatal(err)
	}
	worker := f.successWorker()
	if err = worker.queueExpiredMail(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err = worker.queueExpiredMail(f.ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = f.store.DB.QueryRowContext(f.ctx, `SELECT count(*) FROM jobs WHERE account_id=$1 AND status='queued'`, aid).Scan(&n); err != nil || n != 1 {
		t.Fatal("expiry queued duplicate job", n, err)
	}
	f.step(worker)
	d = mailChange(f, aid, d, "challenge")
	if d.OwnershipVerified {
		t.Fatal("rotated proof remains valid")
	}
	after, err := f.store.mailDesired(f.ctx, Account{ID: aid}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !before.Mailboxes[0].ProofVerified || after.Mailboxes[0].ProofVerified || after.Mailboxes[0].ProofExpiresAt != nil {
		t.Fatal("revocation not propagated")
	}
	f.step(worker)
	f.request(f.admin, "POST", mailboxPath(aid), f.root, "mailbox-proof-invalid", strings.Replace(body, "info", "second", 1), 409)
}

func TestIntegrationMailboxOwnershipAndDeletion(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, d := mailboxProof(f, "mailboxowner")
	other, _ := f.create("mailboxother")
	f.step(f.successWorker())
	body := fmt.Sprintf(`{"mail_domain_id":%q,"local_part":"info","password":"Synthetic-password-123!"}`, d.ID)
	f.request(f.admin, "POST", mailboxPath(other), f.root, "mailbox-wrong-domain", body, 404)
	f.request(f.admin, "POST", mailboxPath(aid), f.root, "mailbox-owner-create", body, 202)
	f.step(f.successWorker())
	list := mailboxList(f, aid)
	if _, err := f.store.DB.ExecContext(f.ctx, `UPDATE accounts SET restrictions='["manual_suspend"]' WHERE id=$1`, aid); err != nil {
		t.Fatal(err)
	}
	f.request(f.admin, "DELETE", mailboxPath(aid)+"/"+list[0].ID, f.root, "mailbox-owner-delete", `{"expected_revision":1}`, 202)
	f.step(f.successWorker())
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "mailbox-host-delete", `{}`, 202)
	f.step(f.successWorker())
	f.request(f.admin, "GET", mailboxPath(aid), f.root, "", "", 404)
}

func TestIntegrationMailboxAuthorization(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, d := mailboxProof(f, "mailboxscope")
	other, _ := f.create("mailboxscopeother")
	f.step(f.successWorker())
	bound := f.key([]string{"hosting.read"}, aid)
	reader := f.key([]string{"hosting.read"}, "")
	manager := f.key([]string{"hosting.mailboxes"}, "")
	f.exec(`UPDATE api_keys SET scopes='["hosting.read","hosting.mailboxes"]' WHERE secret_hash=$1`, hash(bound))
	for _, h := range []http.Handler{f.admin, f.user} {
		f.request(h, "GET", mailboxPath(aid), bound, "", "", 200)
		f.request(h, "GET", mailboxPath(other), bound, "", "", 404)
	}
	body := fmt.Sprintf(`{"mail_domain_id":%q,"local_part":"info","password":"Synthetic-password-123!"}`, d.ID)
	f.request(f.admin, "POST", mailboxPath(aid), reader, "mailbox-scope-reader", body, 403)
	f.request(f.admin, "POST", mailboxPath(aid), bound, "mailbox-scope-bound", body, 403)
	f.request(f.user, "POST", mailboxPath(aid), bound, "mailbox-scope-user", body, 405)
	f.request(f.admin, "POST", mailboxPath(aid), "", "mailbox-scope-none", body, 401)
	integrationStatus(t, integrationRequest(f.admin, "POST", mailboxPath(aid), manager, "mailbox-scope-ip", body, "203.0.113.5:1234"), 403)
	f.request(f.admin, "POST", mailboxPath(aid), manager, "mailbox-scope-manager", body, 202)
	f.step(f.successWorker())
	f.request(f.admin, "GET", mailboxPath(aid), manager, "", "", 403)
}
