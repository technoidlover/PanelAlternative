package control

import (
	"context"
	"fmt"
	"hostingnative/internal/mailroute"
	"testing"
)

func TestIntegrationEndOfDataChecksEntireBatch(t *testing.T) {
	f := newIntegrationFixture(t)
	createBox := func(name string) (string, MailDomain, string) {
		aid, domain := mailboxProof(f, name)
		body := fmt.Sprintf(`{"mail_domain_id":%q,"local_part":"info","password":"Synthetic-policy-123!"}`, domain.ID)
		f.request(f.admin, "POST", mailboxPath(aid), f.root, id("eod_create_"), body, 202)
		f.step(f.successWorker())
		return aid, domain, "info@" + name + ".example.com"
	}
	aid, a, first := createBox("eodfirst")
	bid, _, second := createBox("eodsecond")
	source := mailroute.Store{DB: f.store.DB}
	check := func(addresses []string, want bool) {
		t.Helper()
		got, err := source.CheckRecipients(f.ctx, addresses)
		if err != nil || got != want {
			t.Fatalf("batch=%v got=%v error=%v", addresses, got, err)
		}
	}
	check([]string{first, first, second}, true)
	tx,err:=f.store.DB.BeginTx(f.ctx,nil);if err!=nil{t.Fatal(err)}
	if _,err=enqueue(f.ctx,tx,aid,"apply");err!=nil{tx.Rollback();t.Fatal(err)}
	if err=tx.Commit();err!=nil{t.Fatal(err)}
	check([]string{first,second},false)
	check([]string{second},true)
	f.step(f.successWorker());check([]string{first,second},true)
	check(nil, false)
	check([]string{first, "unknown@eodsecond.example.com"}, false)
	check([]string{first, "../escape@example.com"}, false)
	f.exec(`UPDATE accounts SET restrictions='["billing_suspended"]' WHERE id=$1`, bid)
	check([]string{first}, true)
	check([]string{first, second}, false)
	f.exec(`UPDATE accounts SET restrictions='[]',lifecycle='failed' WHERE id=$1`, bid)
	check([]string{first, second}, false)
	f.exec(`UPDATE accounts SET lifecycle='ready' WHERE id=$1`, bid)
	f.exec(`UPDATE hosting_mail_domains SET verified_at=clock_timestamp()-interval '1 day',verification_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, a.ID)
	check([]string{first, second}, false)
	f.exec(`UPDATE hosting_mail_domains SET verification_expires_at=clock_timestamp()+interval '1 day' WHERE id=$1`, a.ID)
	check([]string{first, second}, true)
	f.exec(`UPDATE hosting_domains SET state='absent' WHERE account_id=$1`, aid)
	check([]string{first, second}, false)
	canceled, cancel := context.WithCancel(f.ctx)
	cancel()
	if ok, err := source.CheckRecipients(canceled, []string{second}); ok || err == nil {
		t.Fatal("database cancellation accepted batch", ok, err)
	}
}
