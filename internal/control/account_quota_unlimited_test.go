package control

import (
	_ "embed"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// Parent combines this fragment into migration 5. Embedding keeps isolated
// PostgreSQL tests runnable from a cross-compiled test binary before integration.
//
//go:embed migrations/0005-unlimited-fragment.sql
var unlimitedQuotaTestFragment string

func TestUnlimitedAccountQuotaZeroIsExplicitAndPackageRemainsImmutable(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(accountQuotaBody(0, 0)))
	in, ok := decodeAccountQuota(httptest.NewRecorder(), r)
	if !ok || in.DiskBytes == nil || *in.DiskBytes != 0 {
		t.Fatal("explicit zero was lost as absent/null", in)
	}
	a := Account{Plan: snapshotPlan(testPlan()), DiskQuotaOverrideBytes: in.DiskBytes}
	base := a.Plan
	if a.effectiveDisk() != 0 || a.effectivePlan().DiskBytes != 0 || a.Plan != base || a.effectivePlan().Inodes != base.Inodes {
		t.Fatal("unlimited changed base/inodes or reverted to package", a)
	}
	a.DiskQuotaOverrideBytes = nil
	if a.effectiveDisk() != base.DiskBytes {
		t.Fatal("null no longer resets to package")
	}
	for _, raw := range []string{`{"expected_revision":0}`, `{"expected_revision":0,"disk_bytes":-1024}`, `{"expected_revision":0,"disk_bytes":1}`, `{"expected_revision":0,"disk_bytes":8388609}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(raw))
		if _, ok := decodeAccountQuota(httptest.NewRecorder(), r); ok {
			t.Fatal("unlimited relaxed unrelated validation")
		}
	}
}

func TestUnlimitedQuotaSampleAndInodeEnforcement(t *testing.T) {
	for _, inodeOver := range []bool{false, true} {
		sample := quotaTestSample()
		sample.LimitBytes, sample.UsedBytes = 0, math.MaxInt64
		if inodeOver {
			sample.UsedInodes = sample.LimitInodes
		}
		sample.OverLimit = inodeOver
		raw, _ := json.Marshal(sample)
		client := &http.Client{Transport: integrationTransport(func(*http.Request) (*http.Response, error) {
			return integrationAgentResponse(200, string(raw))
		})}
		got, err := readQuota(t.Context(), client, "alpha")
		if err != nil || got.LimitBytes != 0 || got.OverLimit != inodeOver || quotaOver(got, 0, got.LimitInodes) != inodeOver {
			t.Fatal("unlimited sample incorrectly enforced bytes or ignored inodes", got, err)
		}
		if !quotaOver(got, 8388608, got.LimitInodes) {
			t.Fatal("restoring a positive byte ceiling did not restore enforcement")
		}
	}
}

func TestIntegrationUnlimitedAccountQuotaReplayRestoreAndWorkerFlag(t *testing.T) {
	f, aid, ep := accountQuotaFixture(t)
	f.exec(unlimitedQuotaTestFragment)
	base := quotaAccount(t, f, aid).Plan
	f.exec(`UPDATE accounts SET restrictions='["billing_suspended","admin_suspended","disk_over_limit"]' WHERE id=$1`, aid)
	sample := quotaTestSample()
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/accounts/apply" {
			t.Fatal("unlimited introduced a runtime capability gate", r.URL)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		desired := quotaAccount(t, f, aid)
		disk := desired.effectiveDisk()
		flag, present := payload["disk_unlimited"]
		if payload["disk_bytes"] != float64(disk) || payload["inodes"] != float64(desired.Plan.Inodes) || (disk == 0 && (!present || flag != true)) || (disk > 0 && present) || payload["suspended"] != true {
			t.Fatal("worker changed legacy payload or lost explicit unlimited flag", payload)
		}
		sample.LimitBytes, sample.LimitInodes = disk, desired.Plan.Inodes
		body, _ := json.Marshal(map[string]any{"status": "applied", "quota_over_limit": quotaOver(sample, disk, sample.LimitInodes)})
		return integrationAgentResponse(200, string(body))
	})
	body := accountQuotaBody(0, 0)
	first := integrationJSON[map[string]string](t, f.request(f.admin, "POST", ep, f.root, "quota-unlimited-first", body, 202))
	f.step(worker)
	a := quotaAccount(t, f, aid)
	if a.DiskQuotaOverrideBytes == nil || *a.DiskQuotaOverrideBytes != 0 || a.Plan != base || a.QuotaRevision != 1 || !reflect.DeepEqual(a.Restrictions, []string{"billing_suspended", "admin_suspended"}) {
		t.Fatal("unlimited did not recover disk-only lock independently", a)
	}
	replay := integrationJSON[map[string]string](t, f.request(f.admin, "POST", ep, f.root, "quota-unlimited-first", body, 202))
	if replay["job_id"] != first["job_id"] || quotaAccount(t, f, aid).QuotaRevision != 1 || f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action='hosting.quota'`, aid) != 1 {
		t.Fatal("unlimited replay changed revision/job/audit")
	}
	client := &http.Client{Transport: integrationTransport(func(*http.Request) (*http.Response, error) { return quotaTestResponse(sample) })}
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: client}).Handler()
	out := integrationJSON[map[string]any](t, f.request(f.user, "GET", strings.TrimSuffix(ep, "quota")+"usage", f.key([]string{"hosting.read"}, aid), "", "", 200))
	if out["disk_limit_bytes"] != float64(0) || out["applied_disk_limit_bytes"] != float64(0) || out["plan_disk_limit_bytes"] != float64(base.DiskBytes) || out["over_limit"] != false {
		t.Fatal("unlimited usage lost base/effective/applied distinction", out)
	}
	// A positive override restores a byte ceiling and can re-add disk_over_limit.
	f.request(f.admin, "POST", ep, f.root, "quota-unlimited-restore-positive", accountQuotaBody(1, 8388608), 202)
	f.step(worker)
	a = quotaAccount(t, f, aid)
	if !reflect.DeepEqual(a.Restrictions, []string{"billing_suspended", "admin_suspended", "disk_over_limit"}) {
		t.Fatal("positive restore did not enforce disk consumption", a)
	}
	// Null restores the pinned package rather than retaining unlimited.
	f.request(f.admin, "POST", ep, f.root, "quota-unlimited-reset-package", accountQuotaBody(2, nil), 202)
	f.step(worker)
	a = quotaAccount(t, f, aid)
	if a.DiskQuotaOverrideBytes != nil || a.QuotaRevision != 3 || a.effectiveDisk() != base.DiskBytes || a.Plan != base || !reflect.DeepEqual(a.Restrictions, []string{"billing_suspended", "admin_suspended"}) {
		t.Fatal("null restore changed package or suspension reasons", a)
	}
}

func TestIntegrationUnlimitedQuotaMonitorInodeBoundAndPlanReset(t *testing.T) {
	f, aid, ep := accountQuotaFixture(t)
	f.exec(unlimitedQuotaTestFragment)
	f.request(f.admin, "POST", ep, f.root, "quota-unlimited-monitor", accountQuotaBody(0, 0), 202)
	f.step(f.successWorker())
	sample := quotaTestSample()
	sample.LimitBytes, sample.UsedBytes = 0, math.MaxInt64
	worker := f.successWorker()
	if err := worker.queueQuotaChange(f.ctx, aid, sample); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM jobs WHERE account_id=$1 AND status='queued'`, aid) != 0 {
		t.Fatal("monitor treated unlimited zero as exhausted disk")
	}
	sample.UsedInodes = sample.LimitInodes
	if err := worker.queueQuotaChange(f.ctx, aid, sample); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM jobs WHERE account_id=$1 AND status='queued'`, aid) != 1 {
		t.Fatal("unlimited disk bypassed inode quota monitoring")
	}
	f.step(worker)
	f.request(f.admin, "POST", "/api/v1/hosting-accounts/"+aid+"/change-plan", f.root, "quota-unlimited-plan-reset", `{"plan_name":"business"}`, 202)
	a := quotaAccount(t, f, aid)
	if a.QuotaRevision != 2 || a.DiskQuotaOverrideBytes != nil || a.effectiveDisk() == 0 || a.PlanName != "business" {
		t.Fatal("plan selection did not reset unlimited override", a)
	}
}
