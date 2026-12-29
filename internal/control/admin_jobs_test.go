package control

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func adminJobsRequest(s *Server, path string, p principal, detail bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r = r.WithContext(context.WithValue(r.Context(), principalContext{}, p))
	r.SetPathValue("id", strings.TrimPrefix(r.URL.Path, "/api/v1/admin/jobs/"))
	w := httptest.NewRecorder()
	if detail {
		s.adminJob(w, r)
	} else {
		s.adminJobs(w, r)
	}
	return w
}

func TestAdminJobsQuery(t *testing.T) {
	for _, raw := range []string{"page=0", "page=1000001", "page=1.0", "page=%2B1", "page=", "per_page=0", "per_page=101", "per_page=999999999999999999999", "status=", "status=pending", "status=FAILED", "status=all&status=failed", "operation=", "operation=Apply", "operation=a1", "operation=" + strings.Repeat("a", 65), "q=%FF", "q=%00", "q=%ZZ", "q=" + url.QueryEscape(strings.Repeat("界", 129)), "q=a&q=b", "page=1&page=2", "per_page=2&per_page=3", "unknown=1", "account_id=foreign", "page=1;status=all"} {
		w := adminJobsRequest(&Server{Role: "admin"}, "/api/v1/admin/jobs?"+raw, principal{Scopes: []string{"server.read"}}, false)
		if w.Code != 400 {
			t.Fatalf("%q: %d %s", raw, w.Code, w.Body.String())
		}
	}
	for _, raw := range []string{"", "status=all", "page=1000000&per_page=100", "q=" + url.QueryEscape(strings.Repeat("界", 128)), "operation=future_operation", "q=%25_%5C%27"} {
		if _, err := parseAdminJobsQuery(raw); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
	}
	q, err := parseAdminJobsQuery("")
	if err != nil || q.Page != 1 || q.PerPage != 25 || q.Status != "all" {
		t.Fatal(q, err)
	}
}

func TestAdminJobsGuards(t *testing.T) {
	for _, tc := range []struct {
		role, account string
		scopes        []string
	}{
		{"admin", "foreign", []string{"*"}}, {"admin", "foreign", []string{"server.read"}},
		{"user", "", []string{"*"}}, {"user", "foreign", []string{"server.read"}}, {"admin", "", []string{"hosting.read"}}, {"admin", "", nil},
	} {
		for _, detail := range []bool{false, true} {
			w := adminJobsRequest(&Server{Role: tc.role}, "/api/v1/admin/jobs/foreign", principal{AccountID: tc.account, Scopes: tc.scopes}, detail)
			if w.Code != 403 {
				t.Fatalf("%+v detail=%v: %d", tc, detail, w.Code)
			}
		}
	}
}

// A database/sql driver checks the actual transaction options, SQL boundaries and
// arguments without requiring PostgreSQL or mutating any tenant data.
type adminJobsDB struct {
	t         *testing.T
	queries   int
	committed bool
	total     int64
	failAt    int
	detail    bool
	missing   bool
	args      []any
}
type adminJobsConnector struct{ state *adminJobsDB }
type adminJobsDriver struct{}

func (adminJobsDriver) Open(string) (driver.Conn, error)                  { return nil, errors.New("use connector") }
func (c adminJobsConnector) Driver() driver.Driver                        { return adminJobsDriver{} }
func (c adminJobsConnector) Connect(context.Context) (driver.Conn, error) { return c.state, nil }
func (d *adminJobsDB) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (d *adminJobsDB) Close() error              { return nil }
func (d *adminJobsDB) Begin() (driver.Tx, error) { return nil, errors.New("use BeginTx") }
func (d *adminJobsDB) BeginTx(_ context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if opts.Isolation != driver.IsolationLevel(sql.LevelRepeatableRead) || !opts.ReadOnly {
		d.t.Fatalf("unsafe transaction: %+v", opts)
	}
	return d, nil
}
func (d *adminJobsDB) Commit() error   { d.committed = true; return nil }
func (d *adminJobsDB) Rollback() error { return nil }

type adminJobsRows struct {
	values  [][]driver.Value
	columns []string
}

func (r *adminJobsRows) Columns() []string { return r.columns }
func (r *adminJobsRows) Close() error      { return nil }
func (r *adminJobsRows) Next(dest []driver.Value) error {
	if len(r.values) == 0 {
		return io.EOF
	}
	copy(dest, r.values[0])
	r.values = r.values[1:]
	return nil
}
func (d *adminJobsDB) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	d.queries++
	if d.failAt == d.queries {
		return nil, errors.New("private database failure")
	}
	if !strings.Contains(query, "LEFT JOIN accounts a ON a.id=j.account_id") {
		d.t.Fatal(query)
	}
	if strings.Contains(query, " LIKE ") || strings.Contains(query, " ILIKE ") {
		d.t.Fatal("wildcard search", query)
	}
	if d.detail {
		if !strings.HasSuffix(query, "WHERE j.id=$1") || len(args) != 1 || args[0].Value != "job_'foreign" {
			d.t.Fatal(query, args)
		}
	} else {
		want := []any{"all", "", "%_'literal"}
		if d.args != nil {
			want = d.args
		}
		for i, v := range want {
			if args[i].Value != v {
				d.t.Fatalf("args: %+v want %+v", args, want)
			}
		}
		if !strings.Contains(query, "strpos(lower(a.username),lower($3))") || !strings.Contains(query, "strpos(lower(j.account_id),lower($3))") || !strings.Contains(query, "strpos(lower(j.id),lower($3))") {
			d.t.Fatal(query)
		}
	}
	if strings.HasPrefix(query, "SELECT count(*)") {
		return &adminJobsRows{[][]driver.Value{{d.total}}, []string{"count"}}, nil
	}
	rows := &adminJobsRows{columns: strings.Split(adminJobColumns, ",")}
	if d.missing {
		return rows, nil
	}
	start, end := int64(0), int64(1)
	if !d.detail {
		if !strings.HasSuffix(query, "ORDER BY j.created_at DESC,j.id DESC LIMIT $4 OFFSET $5") || len(args) != 5 {
			d.t.Fatal(query, args)
		}
		start = args[4].Value.(int64)
		end = start + args[3].Value.(int64)
		if end > d.total {
			end = d.total
		}
	}
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	for i := start; i < end; i++ {
		rows.values = append(rows.values, []driver.Value{fmt.Sprintf("job_%03d", d.total-i), "acc_retained", "apply", "failed", int64(2), "worker\x00\x1berror" + strings.Repeat("界", 4100), now, int64(0), nil, nil, now, now, nil})
	}
	return rows, nil
}
func adminJobsTestServer(t *testing.T, state *adminJobsDB) *Server {
	t.Helper()
	state.t = t
	db := sql.OpenDB(adminJobsConnector{state})
	t.Cleanup(func() { db.Close() })
	return &Server{Role: "admin", Store: &Store{DB: db}}
}

func TestAdminJobsSnapshotPaginationAndErrors(t *testing.T) {
	for _, tc := range []struct {
		query                  string
		page, per, total, rows int
	}{
		{"q=%25_%27literal", 1, 25, 57, 25}, {"q=%25_%27literal&page=2", 2, 25, 57, 25}, {"q=%25_%27literal&page=3", 3, 25, 57, 7},
		{"q=%25_%27literal&page=1000000&per_page=100", 1000000, 100, 57, 0}, {"q=%25_%27literal", 1, 25, 0, 0},
	} {
		state := &adminJobsDB{total: int64(tc.total)}
		s := adminJobsTestServer(t, state)
		w := adminJobsRequest(s, "/api/v1/admin/jobs?"+tc.query, principal{Scopes: []string{"server.read"}}, false)
		var out adminJobsResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if !state.committed || state.queries != 2 || len(out.Data) != tc.rows || out.Data == nil || out.Pagination != (accountListPagination{tc.page, tc.per, int64(tc.total), int64((tc.total + tc.per - 1) / tc.per)}) {
			t.Fatalf("%+v %+v", tc, out)
		}
		for i, j := range out.Data {
			if j.ID != fmt.Sprintf("job_%03d", tc.total-(tc.page-1)*tc.per-i) || j.Username != nil || j.Hostname != nil || j.LeaseUntil != nil || j.Error == "" || strings.Contains(j.Error, "worker") {
				t.Fatal(j)
			}
		}
	}
	for _, failAt := range []int{1, 2} {
		state := &adminJobsDB{total: 57, failAt: failAt}
		s := adminJobsTestServer(t, state)
		w := adminJobsRequest(s, "/api/v1/admin/jobs?q=%25_%27literal", principal{Scopes: []string{"*"}}, false)
		if w.Code != 500 || state.committed || strings.Contains(w.Body.String(), "private database") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestAdminJobDetailBoundIDAndError(t *testing.T) {
	for _, missing := range []bool{false, true} {
		state := &adminJobsDB{detail: true, missing: missing}
		s := adminJobsTestServer(t, state)
		w := adminJobsRequest(s, "/api/v1/admin/jobs/job_'foreign", principal{Scopes: []string{"server.read"}}, true)
		if missing {
			if w.Code != 404 {
				t.Fatal(w.Code)
			}
			continue
		}
		var out AdminJob
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if !utf8.ValidString(out.Error) || utf8.RuneCountInString(out.Error) != 4096 || !strings.HasSuffix(out.Error, "…") || strings.ContainsAny(out.Error, "\x00\x1b") || out.UpdatedAt.IsZero() || out.RunAfter.IsZero() {
			t.Fatal(out)
		}
	}
	for _, raw := range []string{"", "\x00\x1b", "unchanged error", strings.Repeat("界", 4096)} {
		got := boundedAdminJobError(raw)
		if (raw == "") != (got == "") || utf8.RuneCountInString(got) > 4096 {
			t.Fatalf("%q", got)
		}
	}
}

func TestAdminJobsPostgres(t *testing.T) {
	f := newIntegrationFixture(t)
	f.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle) VALUES ('acc_jobs','QueueLiteral','queue@example.com','queue.example.com','basic','deleted')`)
	f.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle) VALUES ('acc_jobs_running','QueueLiteralRunning','running@example.com','running.example.com','basic','ready')`)
	f.exec(`INSERT INTO jobs(id,account_id,operation,status,created_at,updated_at,run_after,error)
 SELECT 'job_'||lpad(n::text,3,'0'),CASE WHEN n=2 THEN 'acc_jobs_running' ELSE 'acc_jobs' END,CASE WHEN n%2=0 THEN 'apply' ELSE 'delete' END,
 CASE WHEN n=1 THEN 'queued' WHEN n=2 THEN 'running' WHEN n%2=0 THEN 'succeeded' ELSE 'failed' END,
 '2026-12-01'::timestamptz,'2026-12-02'::timestamptz,'2026-12-03'::timestamptz,'stored failure'
 FROM generate_series(1,57) n`)
	s := &Server{Role: "admin", Store: f.store}
	p := principal{Scopes: []string{"server.read"}}
	seen := map[string]bool{}
	for page := 1; page <= 3; page++ {
		w := adminJobsRequest(s, fmt.Sprintf("/api/v1/admin/jobs?page=%d", page), p, false)
		var out adminJobsResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if out.Pagination.Total != 57 {
			t.Fatal(out.Pagination)
		}
		for _, j := range out.Data {
			if seen[j.ID] || j.Username == nil || !strings.HasPrefix(*j.Username, "QueueLiteral") {
				t.Fatal(j)
			}
			seen[j.ID] = true
		}
	}
	if len(seen) != 57 {
		t.Fatal(len(seen))
	}
	for _, q := range []string{"QUEUELITERAL", "acc_jobs", "job_001", "%", "' OR 1=1 --"} {
		w := adminJobsRequest(s, "/api/v1/admin/jobs?q="+url.QueryEscape(q), p, false)
		var out adminJobsResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		want := int64(57)
		if q == "job_001" {
			want = 1
		}
		if q == "%" || strings.Contains(q, "OR") {
			want = 0
		}
		if out.Pagination.Total != want {
			t.Fatal(q, out.Pagination)
		}
	}
	for _, status := range []string{"queued", "running", "succeeded", "failed"} {
		w := adminJobsRequest(s, "/api/v1/admin/jobs?status="+status+"&operation=apply", p, false)
		var out adminJobsResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, j := range out.Data {
			if j.Status != status || j.Operation != "apply" {
				t.Fatal(j)
			}
		}
	}
	w := adminJobsRequest(s, "/api/v1/admin/jobs/job_001", p, true)
	var out AdminJob
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Error != "stored failure" {
		t.Fatal(w.Code, w.Body.String())
	}
}
