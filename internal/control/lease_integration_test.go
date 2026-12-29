package control

import (
	"net/http"
	"testing"
)

func TestIntegrationExpiredLeaseAndStaleCompletion(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, jid := f.create("leaseaccount")
	f.exec(`UPDATE jobs SET status='running',attempts=1,lease_until=now()+interval '1 minute' WHERE id=$1`, jid)
	calls := 0
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		calls++
		return integrationAgentResponse(200, `{"status":"applied"}`)
	})
	f.step(worker)
	if calls != 0 {
		t.Fatal("stole a nonexpired lease")
	}
	f.exec(`UPDATE jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, jid)
	f.step(worker)
	f.state(aid, jid, "ready", "succeeded", 2)
	if calls != 1 {
		t.Fatalf("expired lease processed %d times", calls)
	}
	f.exec(`UPDATE accounts SET lifecycle='provisioning' WHERE id=$1`, aid)
	f.exec(`UPDATE jobs SET status='running',attempts=3,lease_until=now()+interval '1 minute' WHERE id=$1`, jid)
	if e := worker.complete(f.ctx, Job{ID: jid, AccountID: aid, Operation: "apply", Attempts: 2}, nil); e != nil {
		t.Fatal(e)
	}
	if f.count(`SELECT count(*) FROM jobs WHERE id=$1 AND status='running' AND attempts=3`, jid) != 1 {
		t.Fatal("stale worker completed newer attempt")
	}
	a, e := f.store.account(f.ctx, aid)
	if e != nil || a.Lifecycle != "provisioning" {
		t.Fatal("stale completion changed account lifecycle", a, e)
	}
}
