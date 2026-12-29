package control

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func quotaTestSample() quotaSample {
	return quotaSample{FilesystemQuota: true, UsedBytes: 12 * 1024 * 1024, LimitBytes: 128 * 1024 * 1024, UsedInodes: 4, LimitInodes: 8192, SampledAt: time.Now().UTC()}
}
func quotaTestResponse(s quotaSample) (*http.Response, error) {
	s.SampledAt = time.Now().UTC()
	s.OverLimit = quotaOver(s, s.LimitBytes, s.LimitInodes)
	body, _ := json.Marshal(s)
	return integrationAgentResponse(200, string(body))
}

func TestIntegrationQuotaDowngradeMonitorAndIndependentLocks(t *testing.T) {
	f := newIntegrationFixture(t)
	sample := quotaTestSample()
	seenPayloads := []bool{}
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/quota" {
			return quotaTestResponse(sample)
		}
		if r.URL.Path != "/v1/accounts/apply" {
			t.Fatal(r.URL.Path)
		}
		raw, e := io.ReadAll(r.Body)
		if e != nil {
			t.Fatal(e)
		}
		var payload map[string]any
		if json.Unmarshal(raw, &payload) != nil {
			t.Fatal("invalid payload")
		}
		sample.LimitBytes = int64(payload["disk_bytes"].(float64))
		sample.LimitInodes = int64(payload["inodes"].(float64))
		seenPayloads = append(seenPayloads, payload["suspended"].(bool))
		outcome := quotaOver(sample, sample.LimitBytes, sample.LimitInodes)
		body, _ := json.Marshal(map[string]any{"status": "applied", "quota_over_limit": outcome})
		return integrationAgentResponse(200, string(body))
	})
	worker.Probe = func(_ context.Context, a Account, _ bool) error {
		hasManaged := false
		for _, r := range a.Restrictions {
			if r == "disk_over_limit" {
				hasManaged = true
			}
		}
		if hasManaged != quotaOver(sample, sample.LimitBytes, sample.LimitInodes) {
			t.Fatal("readiness probe used old quota restriction", a.Restrictions)
		}
		return nil
	}
	aid, _ := f.create("quotapolicy")
	f.step(worker)
	_, e := f.store.DB.ExecContext(f.ctx, `INSERT INTO plans(name,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes) VALUES('qsmall',100,268435456,64,8388608,64)`)
	if e != nil {
		t.Fatal(e)
	}
	endpoint := "/api/v1/hosting-accounts/" + aid
	f.request(f.admin, "POST", endpoint+"/change-plan", f.root, "quota-small-plan", `{"plan_name":"qsmall"}`, 202)
	f.step(worker)
	a, _ := f.store.account(f.ctx, aid)
	if len(a.Restrictions) != 1 || a.Restrictions[0] != "disk_over_limit" || seenPayloads[len(seenPayloads)-1] {
		t.Fatal(a, seenPayloads)
	}
	f.request(f.admin, "POST", endpoint+"/suspend", f.root, "quota-billing-lock", `{"reason":"billing_suspended"}`, 202)
	f.step(worker)
	sample.UsedBytes = 2 * 1024 * 1024
	if e = worker.SweepQuota(f.ctx); e != nil {
		t.Fatal(e)
	}
	if e = worker.SweepQuota(f.ctx); e != nil {
		t.Fatal(e)
	}
	var active int
	if e = f.store.DB.QueryRowContext(f.ctx, `SELECT count(*) FROM jobs WHERE account_id=$1 AND status IN ('queued','running')`, aid).Scan(&active); e != nil || active != 1 {
		t.Fatal(active, e)
	}
	f.step(worker)
	a, _ = f.store.account(f.ctx, aid)
	if len(a.Restrictions) != 1 || a.Restrictions[0] != "billing_suspended" || !seenPayloads[len(seenPayloads)-1] {
		t.Fatal("recovery cleared external lock", a.Restrictions, seenPayloads)
	}
	f.request(f.admin, "POST", endpoint+"/unsuspend", f.root, "quota-billing-clear", `{"reason":"billing_suspended"}`, 202)
	f.step(worker)
	a, _ = f.store.account(f.ctx, aid)
	if len(a.Restrictions) != 0 || seenPayloads[len(seenPayloads)-1] {
		t.Fatal(a.Restrictions, seenPayloads)
	}
}
func TestIntegrationQuotaUsageAuthorizationAndUnavailable(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("quotaone")
	bid, _ := f.create("quotatwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	available := true
	sample := quotaTestSample()
	client := &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if !available {
			return integrationAgentResponse(503, `{"error":"private device path"}`)
		}
		return quotaTestResponse(sample)
	})}
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: client}).Handler()
	reader := f.key([]string{"hosting.read"}, aid)
	other := f.key([]string{"hosting.read"}, bid)
	endpoint := "/api/v1/hosting-accounts/" + aid + "/usage"
	f.request(f.user, "GET", endpoint, other, "", "", 404)
	view := f.request(f.user, "GET", endpoint, reader, "", "", 200)
	var out map[string]any
	_ = json.Unmarshal(view.Body.Bytes(), &out)
	if out["filesystem_quota"] != true || out["plan_disk_limit_bytes"] != float64(134217728) || out["quota_scope"] != "account_volume" {
		t.Fatal(out)
	}
	available = false
	failure := f.request(f.user, "GET", endpoint, reader, "", "", 503)
	if strings.Contains(failure.Body.String(), "private device") {
		t.Fatal("leaked quota device")
	}
}
func TestIntegrationQuotaStaleLeaseCannotChangePolicy(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, jid := f.create("quotalease")
	if _, e := f.store.DB.ExecContext(f.ctx, `UPDATE jobs SET status='running',attempts=2 WHERE id=$1`, jid); e != nil {
		t.Fatal(e)
	}
	outcome := true
	worker := f.successWorker()
	if e := worker.completeWithQuota(f.ctx, Job{ID: jid, AccountID: aid, Operation: "apply", Attempts: 1}, nil, &outcome); e != nil {
		t.Fatal(e)
	}
	a, _ := f.store.account(f.ctx, aid)
	if len(a.Restrictions) != 0 || a.Lifecycle != "provisioning" {
		t.Fatal("stale lease changed quota policy", a)
	}
}
func TestQuotaSampleRejectsFalseEnforcementAndMalformedCounters(t *testing.T) {
	for _, kind := range []string{"disabled", "negative", "zero_limit", "stale", "wrong_over", "db_accounted"} {
		sample := quotaTestSample()
		switch kind {
		case "disabled":
			sample.FilesystemQuota = false
		case "negative":
			sample.UsedBytes = -1
		case "zero_limit":
			sample.LimitInodes = 0
		case "stale":
			sample.SampledAt = time.Now().Add(-time.Hour)
		case "wrong_over":
			sample.OverLimit = true
		case "db_accounted":
			sample.DBAccounting = true
		}
		raw, _ := json.Marshal(sample)
		client := &http.Client{Transport: integrationTransport(func(*http.Request) (*http.Response, error) { return integrationAgentResponse(200, string(raw)) })}
		if _, e := readQuota(t.Context(), client, "alpha"); e == nil {
			t.Fatal("accepted invalid quota sample", kind)
		}
	}
}
