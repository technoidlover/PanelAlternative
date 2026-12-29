package control

import (
	"fmt"
	"testing"
)

func TestIntegrationGuardedChangePlanRejectsDriftAndReplays(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("bulkguard")
	f.step(f.successWorker())
	path := "/api/v1/hosting-accounts/" + aid + "/change-plan"
	body := `{"plan_name":"business","expected_plan_name":"basic","expected_plan_version":1,"expected_quota_revision":0,"expected_target_version":1}`
	f.request(f.admin, "POST", path, f.root, "guard-incomplete", `{"plan_name":"business","expected_plan_name":"basic"}`, 400)
	f.exec(`UPDATE accounts SET quota_revision=1 WHERE id=$1`, aid)
	f.request(f.admin, "POST", path, f.root, "guard-stale-account", body, 409)
	f.exec(`UPDATE accounts SET quota_revision=0 WHERE id=$1`, aid)
	wrongTarget := fmt.Sprintf(`{"plan_name":"business","expected_plan_name":"basic","expected_plan_version":1,"expected_quota_revision":0,"expected_target_version":%d}`, 999)
	f.request(f.admin, "POST", path, f.root, "guard-stale-target", wrongTarget, 409)
	w := f.request(f.admin, "POST", path, f.root, "guard-success-01", body, 202)
	job := integrationJSON[map[string]string](t, w)["job_id"]
	f.step(f.successWorker())
	replay := integrationJSON[map[string]string](t, f.request(f.admin, "POST", path, f.root, "guard-success-01", body, 202))
	if replay["job_id"] != job {
		t.Fatal("replay enqueued another operation")
	}
	a, err := f.store.account(f.ctx, aid)
	if err != nil || a.PlanName != "business" || a.QuotaRevision != 1 {
		t.Fatal(a, err)
	}
}
