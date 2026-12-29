package control

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

//go:embed migrations/0005-inventory-fragment.sql
var quotaMonitorInventoryTestFragment string

func TestIntegrationQuotaMonitorPersistsSuccessFailureAndRecovery(t *testing.T) {
	f := newIntegrationFixture(t)
	f.exec(quotaMonitorInventoryTestFragment)
	aid, _ := f.create("quotasampling")
	f.step(f.successWorker())
	available := true
	sample := quotaTestSample()
	worker := f.worker(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/quota" {
			t.Fatal(r.URL)
		}
		if !available {
			return integrationAgentResponse(503, `{"error":"SECRET-agent-path-or-credential"}`)
		}
		return quotaTestResponse(sample)
	})
	var used, inodes int64
	var measured time.Time
	var usable bool
	read := func() {
		t.Helper()
		if err := f.store.DB.QueryRowContext(f.ctx, `SELECT disk_used_bytes,inodes_used,sampled_at,available FROM admin_usage_samples WHERE account_id=$1`, aid).Scan(&used, &inodes, &measured, &usable); err != nil {
			t.Fatal(err)
		}
	}
	if err := worker.SweepQuota(f.ctx); err != nil {
		t.Fatal(err)
	}
	read()
	if !usable || used != sample.UsedBytes || inodes != sample.UsedInodes || measured.IsZero() {
		t.Fatal("monitor did not persist validated sample", used, inodes, measured, usable)
	}
	before := measured
	available, worker.quotaCursor = false, ""
	if err := worker.SweepQuota(f.ctx); err != nil {
		t.Fatal(err)
	}
	read()
	if usable || used != sample.UsedBytes || inodes != sample.UsedInodes || !measured.Equal(before) {
		t.Fatal("failure fabricated zero counters or discarded historical sample")
	}
	var raw string
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT to_jsonb(s)::text FROM admin_usage_samples s WHERE account_id=$1`, aid).Scan(&raw); err != nil || strings.Contains(raw, "SECRET") {
		t.Fatal("agent failure details persisted", err)
	}
	available, worker.quotaCursor, sample.UsedBytes = true, "", 0
	if err := worker.SweepQuota(f.ctx); err != nil {
		t.Fatal(err)
	}
	read()
	if !usable || used != 0 || inodes != sample.UsedInodes {
		t.Fatal("recovery lost legitimate zero or availability")
	}
}

func TestIntegrationQuotaMonitorReturnsPersistenceErrorsAndRetriesCursor(t *testing.T) {
	for _, available := range []bool{true, false} {
		name := "failure"
		if available {
			name = "sample"
		}
		t.Run(name, func(t *testing.T) {
			f := newIntegrationFixture(t)
			f.exec(quotaMonitorInventoryTestFragment)
			aid, _ := f.create("quotapersist")
			f.step(f.successWorker())
			worker := f.worker(func(*http.Request) (*http.Response, error) {
				if !available {
					return integrationAgentResponse(503, `{"error":"SECRET-private-agent-message"}`)
				}
				return quotaTestResponse(quotaTestSample())
			})
			f.exec(`CREATE FUNCTION reject_quota_sample_record() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'sample persistence fixture failure'; END $$;
CREATE TRIGGER reject_quota_sample_record BEFORE INSERT ON admin_usage_samples FOR EACH ROW EXECUTE FUNCTION reject_quota_sample_record()`)
			err := worker.SweepQuota(f.ctx)
			if err == nil || !strings.Contains(err.Error(), "record") || strings.Contains(err.Error(), "SECRET") || worker.quotaCursor != "" || f.count(`SELECT count(*) FROM admin_usage_samples WHERE account_id=$1`, aid) != 0 {
				t.Fatal("persistence failure was ignored, leaked an agent error, or advanced the cursor", err, worker.quotaCursor)
			}
			f.exec(`DROP TRIGGER reject_quota_sample_record ON admin_usage_samples`)
			if err := worker.SweepQuota(f.ctx); err != nil {
				t.Fatal(err)
			}
			var raw []byte
			if err := f.store.DB.QueryRowContext(f.ctx, `SELECT to_jsonb(s) FROM admin_usage_samples s WHERE account_id=$1`, aid).Scan(&raw); err != nil {
				t.Fatal("failed cursor was not retried", err)
			}
			var row map[string]any
			if json.Unmarshal(raw, &row) != nil || row["available"] != available {
				t.Fatal("retried sample availability incorrect")
			}
			if !available && (row["disk_used_bytes"] != nil || row["inodes_used"] != nil || row["sampled_at"] != nil) {
				t.Fatal("first unavailable sample fabricated measurements")
			}
		})
	}
}
