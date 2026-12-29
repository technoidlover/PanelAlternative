package control

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func inventoryRequest(s *Server, kind, raw string, p principal) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/v1/admin/inventory/"+kind+raw, nil)
	r.SetPathValue("kind", kind)
	r = r.WithContext(context.WithValue(r.Context(), principalContext{}, p))
	w := httptest.NewRecorder()
	s.adminInventory(w, r)
	return w
}

func TestAdminInventoryQuery(t *testing.T) {
	for _, raw := range []string{"q=%FF", "q=%00", "q=%0A", "q=%ZZ", "q=a&q=b", "page=0", "page=1000001", "page=1.5", "page=+1", "page=", "per_page=101", "per_page=0", "per_page=99999999999999999999", "status=ready", "status=", "status=present&status=absent", "kind=alias", "account_id=foreign", "q=a;page=1", "q=" + url.QueryEscape(strings.Repeat("界", 129))} {
		if _, err := parseAdminInventoryQuery(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"", "q=", "status=present&page=1000000&per_page=100", "q=%25_%27%5C", "q=" + url.QueryEscape(strings.Repeat("界", 128))} {
		if _, err := parseAdminInventoryQuery(raw); err != nil {
			t.Errorf("rejected %q", raw)
		}
	}
	q, err := parseAdminInventoryQuery("")
	if err != nil || q.Page != 1 || q.PerPage != 25 || q.Status != "all" {
		t.Fatal(q, err)
	}
}

func TestAdminInventoryMeasuredSnapshotAndUnavailable(t *testing.T) {
	for _, missing := range []bool{false, true} {
		d := &inventoryDB{t: t, quota: true, missing: missing, status: "all", q: "%_literal"}
		db := sql.OpenDB(inventoryConnector{d})
		w := inventoryRequest(&Server{Role: "admin", Store: &Store{DB: db}}, "over-quota", "?q=%25_literal", principal{Scopes: []string{"hosting.read"}})
		db.Close()
		var out adminQuotaInventoryResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || d.calls != 3 || !d.committed || out.Available == missing || out.Coverage.FailedAccounts != 1 {
			t.Fatal(w.Code, w.Body.String(), d)
		}
		if missing {
			if len(out.Data) != 0 || out.Coverage.MissingAccounts != 3 || out.Pagination.Total != 0 {
				t.Fatal(out)
			}
		} else if len(out.Data) != 1 || out.Data[0].AccountID != "acc_measured" || !out.Data[0].OverDisk {
			t.Fatal(out)
		}
	}
	for _, fail := range []int{1, 2, 3} {
		d := &inventoryDB{t: t, quota: true, status: "all", failAt: fail}
		db := sql.OpenDB(inventoryConnector{d})
		w := inventoryRequest(&Server{Role: "admin", Store: &Store{DB: db}}, "over-quota", "", principal{Scopes: []string{"hosting.read"}})
		db.Close()
		if w.Code != 500 || d.committed || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, p := range []principal{{AccountID: "foreign", Scopes: []string{"*"}}, {Scopes: []string{"server.read"}}} {
		w := inventoryRequest(&Server{Role: "admin"}, "over-quota", "", p)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}

//go:embed migrations/0005-inventory-fragment.sql
var inventoryTestSchema string

func TestIntegrationAdminInventoryMeasuredUsage(t *testing.T) {
	f := newIntegrationFixture(t)
	f.exec(inventoryTestSchema)
	names := []string{"invbytes", "invequal", "invinodes", "invnolimit", "invfailed", "invmissing", "invstale"}
	ids := make([]string, len(names))
	for i, name := range names {
		ids[i], _ = f.create(name)
		f.exec(`UPDATE accounts SET lifecycle='ready' WHERE id=$1`, ids[i])
	}
	f.exec(`UPDATE accounts SET disk_quota_override_bytes=0 WHERE id=$1`, ids[3])
	for i := range names {
		if i == 5 {
			continue
		}
		sample := quotaSample{FilesystemQuota: true, UsedBytes: 134217729, UsedInodes: 1, SampledAt: time.Now().UTC()}
		if i == 1 {
			sample.UsedBytes = 134217728
			sample.UsedInodes = 8192
		}
		if i == 2 {
			sample.UsedBytes = 1
			sample.UsedInodes = 8193
		}
		if err := f.store.recordAdminUsageSample(f.ctx, ids[i], sample); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.store.recordAdminUsageFailure(f.ctx, ids[4]); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE admin_usage_samples SET sampled_at=now()-interval '10 minutes' WHERE account_id=$1`, ids[6])
	// Restriction flags deliberately contradict measurements and must not matter.
	f.exec(`UPDATE accounts SET restrictions='["disk_over_limit"]' WHERE id=$1`, ids[1])
	s := &Server{Role: "admin", Store: f.store}
	w := inventoryRequest(s, "over-quota", "", principal{Scopes: []string{"hosting.read"}})
	var out adminQuotaInventoryResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Pagination.Total != 3 || len(out.Data) != 3 || out.Coverage.SampledAccounts != 5 || out.Coverage.FailedAccounts != 1 || out.Coverage.MissingAccounts != 1 || out.Coverage.StaleAccounts != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	seen := map[string]AdminInventoryQuota{}
	for _, row := range out.Data {
		seen[row.AccountID] = row
	}
	if !seen[ids[0]].OverDisk || !seen[ids[2]].OverInodes || !seen[ids[6]].Stale {
		t.Fatal(out)
	}
	for _, id := range []string{ids[1], ids[3], ids[4], ids[5]} {
		if _, ok := seen[id]; ok {
			t.Fatal("false over-quota", id)
		}
	}
	for _, tc := range []struct {
		raw   string
		total int64
	}{{"?status=fresh", 2}, {"?status=stale", 1}, {"?q=invnolimit", 0}, {"?q=invmissing", 0}} {
		w = inventoryRequest(s, "over-quota", tc.raw, principal{Scopes: []string{"hosting.read"}})
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Pagination.Total != tc.total {
			t.Fatal(tc, w.Code, w.Body.String())
		}
		if tc.raw == "?q=invmissing" && out.Available {
			t.Fatal("missing sample reported available", out)
		}
	}
	// Failure preserves previous values but removes them from usable coverage.
	var used int64
	var available bool
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT disk_used_bytes,available FROM admin_usage_samples WHERE account_id=$1`, ids[4]).Scan(&used, &available); err != nil || available || used != 134217729 {
		t.Fatal(used, available, err)
	}
	// A delayed observation cannot replace the latest successful measurement.
	old := quotaSample{FilesystemQuota: true, UsedBytes: 1, UsedInodes: 1, SampledAt: time.Now().Add(-time.Hour)}
	if err := f.store.recordAdminUsageSample(f.ctx, ids[0], old); err != nil {
		t.Fatal(err)
	}
	if err := f.store.DB.QueryRowContext(f.ctx, `SELECT disk_used_bytes FROM admin_usage_samples WHERE account_id=$1`, ids[0]).Scan(&used); err != nil || used != 134217729 {
		t.Fatal(used, err)
	}
}

func TestAdminInventoryPersistenceRejectsInvalidSamples(t *testing.T) {
	valid := quotaSample{FilesystemQuota: true, UsedBytes: 0, UsedInodes: 0, SampledAt: time.Now()}
	for _, sample := range []quotaSample{{}, {FilesystemQuota: true, UsedBytes: -1, SampledAt: time.Now()}, {FilesystemQuota: true, UsedInodes: -1, SampledAt: time.Now()}, {FilesystemQuota: true, SampledAt: time.Now().Add(time.Hour)}} {
		if err := (&Store{}).recordAdminUsageSample(context.Background(), "acc_test", sample); err == nil {
			t.Fatal("invalid sample accepted", sample)
		}
	}
	if err := (&Store{}).recordAdminUsageSample(context.Background(), "", valid); err == nil {
		t.Fatal("empty account accepted")
	}
	if err := (&Store{}).recordAdminUsageFailure(context.Background(), ""); err == nil {
		t.Fatal("empty account failure accepted")
	}
}

func TestAdminInventoryAuthorizationAndUnavailable(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
		want          int
	}{
		{"user", "", []string{"*"}, 404}, {"user", "owner", []string{"hosting.read"}, 404},
		{"admin", "owner", []string{"*"}, 403}, {"admin", "foreign", []string{"hosting.read"}, 403},
		{"admin", "", []string{"server.read"}, 403}, {"admin", "", nil, 403},
	} {
		w := inventoryRequest(&Server{Role: tc.role}, "domains", "", principal{AccountID: tc.account, Scopes: tc.scopes})
		if w.Code != tc.want {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	p := principal{Scopes: []string{"hosting.read"}}
	for _, kind := range []string{"subdomains", "bandwidth"} {
		// No Store or AgentClient: unavailable tools must not touch SQL or call a
		// per-account RPC, nor expose policy restrictions as current usage.
		w := inventoryRequest(&Server{Role: "admin"}, kind, "?page=2&per_page=100", p)
		var out adminInventoryResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Available || out.Note == "" || out.Data == nil || len(out.Data) != 0 || out.Pagination.Total != 0 || out.Pagination.Page != 2 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, tc := range []struct {
		kind, raw string
		want      int
	}{{"unknown", "", 404}, {"domains", "?", 400}, {"bandwidth", "?per_page=101", 400}, {"domains", "?unexpected=1", 400}, {"domains", "?status=stale", 400}, {"over-quota", "?status=present", 400}} {
		w := inventoryRequest(&Server{Role: "admin"}, tc.kind, tc.raw, p)
		if w.Code != tc.want {
			t.Fatal(tc, w.Code)
		}
	}
}

type inventoryDB struct {
	t               *testing.T
	total           int64
	calls, failAt   int
	committed       bool
	kind, status, q string
	quota           bool
	missing         bool
}
type inventoryConnector struct{ state *inventoryDB }
type inventoryDriver struct{}

func (inventoryDriver) Open(string) (driver.Conn, error)                  { return nil, errors.New("use connector") }
func (c inventoryConnector) Driver() driver.Driver                        { return inventoryDriver{} }
func (c inventoryConnector) Connect(context.Context) (driver.Conn, error) { return c.state, nil }
func (d *inventoryDB) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (d *inventoryDB) Close() error              { return nil }
func (d *inventoryDB) Begin() (driver.Tx, error) { return nil, errors.New("use BeginTx") }
func (d *inventoryDB) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if opts.Isolation != driver.IsolationLevel(sql.LevelRepeatableRead) || !opts.ReadOnly {
		d.t.Fatal(opts)
	}
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 5*time.Second {
		d.t.Fatal("missing query deadline")
	}
	return d, nil
}
func (d *inventoryDB) Commit() error   { d.committed = true; return nil }
func (d *inventoryDB) Rollback() error { return nil }

type inventoryRows struct {
	columns []string
	values  [][]driver.Value
}

func (r *inventoryRows) Columns() []string { return r.columns }
func (r *inventoryRows) Close() error      { return nil }
func (r *inventoryRows) Next(dest []driver.Value) error {
	if len(r.values) == 0 {
		return io.EOF
	}
	copy(dest, r.values[0])
	r.values = r.values[1:]
	return nil
}
func (d *inventoryDB) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	d.calls++
	if d.calls == d.failAt {
		return nil, errors.New("private inventory database error")
	}
	if d.quota {
		if !strings.HasPrefix(query, adminQuotaInventoryCTE) || strings.Contains(query, "restrictions") {
			d.t.Fatal(query)
		}
		if len(args) < 1 || args[0].Value != d.q {
			d.t.Fatal(args)
		}
		if d.calls == 1 {
			sampled, missing := int64(2), int64(1)
			if d.missing {
				sampled = 0
				missing = 3
			}
			return &inventoryRows{columns: []string{"total", "sampled", "missing", "failed", "stale", "at"}, values: [][]driver.Value{{int64(4), sampled, missing, int64(1), int64(0), time.Now().UTC()}}}, nil
		}
		if !strings.Contains(query, adminQuotaInventoryOver) || len(args) < 2 || args[1].Value != d.status {
			d.t.Fatal(query, args)
		}
		total := int64(1)
		if d.missing {
			total = 0
		}
		if d.calls == 2 {
			return &inventoryRows{columns: []string{"count"}, values: [][]driver.Value{{total}}}, nil
		}
		if !strings.HasSuffix(query, "ORDER BY username,id LIMIT $3 OFFSET $4") || len(args) != 4 || args[2].Value.(int64) > 100 {
			d.t.Fatal(query, args)
		}
		rows := &inventoryRows{columns: []string{"id", "username", "hostname", "lifecycle", "bytes", "disk_limit", "inodes", "inodes_limit", "at", "stale", "over_disk", "over_inodes"}}
		if total > 0 {
			rows.values = [][]driver.Value{{"acc_measured", "measured", "measured.example.test", "ready", int64(200), int64(100), int64(3), int64(10), time.Now().UTC(), false, true, false}}
		}
		return rows, nil
	}
	if !strings.Contains(query, adminInventoryFrom+adminInventoryWhere) || strings.Contains(query, "LIKE") {
		d.t.Fatal(query)
	}
	if len(args) < 3 || args[0].Value != d.kind || args[1].Value != d.status || args[2].Value != d.q {
		d.t.Fatal(args)
	}
	if strings.HasPrefix(query, "SELECT count(*)") {
		return &inventoryRows{columns: []string{"count"}, values: [][]driver.Value{{d.total}}}, nil
	}
	if !strings.HasSuffix(query, "ORDER BY d.hostname,d.id LIMIT $4 OFFSET $5") || len(args) != 5 {
		d.t.Fatal(query, args)
	}
	per, offset := args[3].Value.(int64), args[4].Value.(int64)
	if per > 100 || per < 1 || offset < 0 {
		d.t.Fatal(args)
	}
	rows := &inventoryRows{columns: []string{"id", "hostname", "kind", "state", "created_at", "account_id", "username", "account_hostname", "lifecycle"}}
	for i := offset; i < d.total && i < offset+per; i++ {
		kind := "primary"
		if d.kind == "aliases" || i%2 == 1 {
			kind = "alias"
		}
		state := "present"
		if d.status == "absent" {
			state = "absent"
		}
		rows.values = append(rows.values, []driver.Value{fmt.Sprintf("dom_%03d", i), fmt.Sprintf("host%03d.example.test", i), kind, state, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), fmt.Sprintf("acc_%d", i%2), fmt.Sprintf("owner%d", i%2), fmt.Sprintf("owner%d.example.test", i%2), "ready"})
	}
	return rows, nil
}

func TestAdminInventorySnapshotOwnershipPaginationErrors(t *testing.T) {
	for _, tc := range []struct {
		kind, raw, status, q    string
		page, per, total, count int
	}{
		{"domains", "?q=%25_%27", "all", "%_'", 1, 25, 57, 25},
		{"aliases", "?page=3&status=absent", "absent", "", 3, 25, 57, 7},
		{"domains", "?page=1000000&per_page=100", "all", "", 1000000, 100, 57, 0},
		{"domains", "?per_page=100", "all", "", 1, 100, 205, 100},
		{"domains", "", "all", "", 1, 25, 0, 0},
	} {
		d := &inventoryDB{t: t, total: int64(tc.total), kind: tc.kind, status: tc.status, q: tc.q}
		db := sql.OpenDB(inventoryConnector{d})
		w := inventoryRequest(&Server{Role: "admin", Store: &Store{DB: db}}, tc.kind, tc.raw, principal{Scopes: []string{"hosting.read"}})
		db.Close()
		var out adminInventoryResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if !d.committed || d.calls != 2 || !out.Available || out.Pagination.Total != int64(tc.total) || out.Pagination.Page != tc.page || out.Pagination.PerPage != tc.per || out.Pagination.TotalPages != int64((tc.total+tc.per-1)/tc.per) || len(out.Data) != tc.count {
			t.Fatal(out, d)
		}
		for _, row := range out.Data {
			if row.AccountID == "" || row.Username == "" || row.AccountHostname == "" {
				t.Fatal("missing owner", row)
			}
		}
	}
	for _, fail := range []int{1, 2} {
		d := &inventoryDB{t: t, total: 57, kind: "domains", status: "all", failAt: fail}
		db := sql.OpenDB(inventoryConnector{d})
		w := inventoryRequest(&Server{Role: "admin", Store: &Store{DB: db}}, "domains", "", principal{Scopes: []string{"*"}})
		db.Close()
		if w.Code != 500 || d.committed || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), `"data"`) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
