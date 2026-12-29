package control

import (
	"context"
	"fmt"
	"hostingnative/internal/mailroute"
	"testing"
)

func TestIntegrationSMTPRoutingEligibility(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, d := mailboxProof(f, "smtproute")
	body := fmt.Sprintf(`{"mail_domain_id":%q,"local_part":"info","password":"Synthetic-password-123!"}`, d.ID)
	f.request(f.admin, "POST", mailboxPath(aid), f.root, "smtp-create-mailbox", body, 202)
	router := mailroute.Store{DB: f.store.DB}
	lookup := func(table, key, want string) {
		t.Helper()
		got := router.Lookup(f.ctx, table, key)
		if got != want {
			t.Fatalf("%s %s: %q want %q", table, key, got, want)
		}
	}
	lookup("domains", "smtproute.example.com", "OK 1")
	lookup("recipients", "info@smtproute.example.com", "TEMP 4.3.0 Mailbox temporarily unavailable")
	f.step(f.successWorker())
	lookup("recipients", "info@smtproute.example.com", "OK 1")
	lookup("transport", "info@smtproute.example.com", "OK lmtp:unix:/run/hosting-native-mail/smtproute/lmtp-postfix")
	for _, key := range []string{"unknown@smtproute.example.com", "info+tag@smtproute.example.com", "info@outside.example.com", "smtproute.example.com", "*"} {
		lookup("recipients", key, "NOTFOUND ")
		lookup("transport", key, "NOTFOUND ")
	}
	lookup("domains", "outside.example.com", "NOTFOUND ")
	lookup("unsafe", "info@smtproute.example.com", "PERM Unknown routing table")
	f.exec(`UPDATE accounts SET restrictions='["billing_suspended"]' WHERE id=$1`, aid)
	lookup("domains", "smtproute.example.com", "OK 1")
	lookup("recipients", "info@smtproute.example.com", "TEMP 4.3.0 Mailbox temporarily unavailable")
	f.exec(`UPDATE accounts SET restrictions='[]',lifecycle='failed' WHERE id=$1`, aid)
	lookup("transport", "info@smtproute.example.com", "TEMP 4.3.0 Mailbox temporarily unavailable")
	f.exec(`UPDATE accounts SET lifecycle='ready' WHERE id=$1`, aid)
	f.exec(`UPDATE hosting_mail_domains SET verification_expires_at=clock_timestamp()-interval '1 second',verified_at=clock_timestamp()-interval '1 day' WHERE id=$1`, d.ID)
	lookup("domains", "smtproute.example.com", "NOTFOUND ")
	lookup("recipients", "info@smtproute.example.com", "TEMP 4.3.0 Mailbox temporarily unavailable")
	f.exec(`UPDATE hosting_mail_domains SET verification_expires_at=clock_timestamp()+interval '1 day' WHERE id=$1`, d.ID)
	f.exec(`UPDATE hosting_mailboxes SET state='absent',password_hash='' WHERE account_id=$1`, aid)
	lookup("recipients", "info@smtproute.example.com", "NOTFOUND ")
	f.exec(`UPDATE accounts SET lifecycle='deleting' WHERE id=$1`, aid)
	lookup("domains", "smtproute.example.com", "NOTFOUND ")
	canceled, cancel := context.WithCancel(f.ctx)
	cancel()
	if got := router.Lookup(canceled, "domains", "smtproute.example.com"); got != "TEMP 4.3.0 Routing database unavailable" {
		t.Fatal("canceled database lookup did not fail closed", got)
	}
}
