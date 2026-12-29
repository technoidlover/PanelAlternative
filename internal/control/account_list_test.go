package control

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestAccountListQuery(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      accountListQuery
	}{
		{"defaults", "", accountListQuery{Page: 1, PerPage: 200}},
		{"all_status", "status=all", accountListQuery{Page: 1, PerPage: 200}},
		{"bounds", "page=1000000&per_page=1&status=provisioning", accountListQuery{Page: 1000000, PerPage: 1, Status: "provisioning"}},
		{"literal", "q=" + url.QueryEscape(" %_\\ ĐẶNG "), accountListQuery{Q: " %_\\ ĐẶNG ", Page: 1, PerPage: 200}},
		{"unicode_limit", "q=" + url.QueryEscape(strings.Repeat("界", 128)), accountListQuery{Q: strings.Repeat("界", 128), Page: 1, PerPage: 200}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseAccountListQuery(tc.raw)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestAccountListInvalidQuery(t *testing.T) {
	for i, raw := range []string{
		"page=0", "page=-1", "page=1000001", "page=99999999999999999999999", "page=1.5", "page=", "page=%2B1", "page=+1", "page=１",
		"per_page=0", "per_page=-1", "per_page=201", "per_page=", "per_page=1e2", "per_page=99999999999999999999999",
		"status=processing", "status=deleting", "status=READY", "q=" + strings.Repeat("a", 129), "q=" + url.QueryEscape(strings.Repeat("界", 129)),
		"q=%FF", "q=%00", "q=%ZZ", "page=1;per_page=2", "q=a&q=b", "status=ready&status=failed", "page=1&page=2", "per_page=1&per_page=2",
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			// A nil store ensures malformed input is rejected before database access.
			s := &Server{}
			r := httptest.NewRequest("GET", "/api/v1/hosting-accounts", nil)
			r.URL.RawQuery = raw
			w := httptest.NewRecorder()
			s.accounts(w, r)
			if w.Code != 400 || w.Body.String() != "{\"code\":\"invalid_query\",\"error\":\"invalid query parameters\"}\n" {
				t.Fatalf("%q: %d %s", raw, w.Code, w.Body.String())
			}
		})
	}
}

func TestAccountListIntegration(t *testing.T) {
	f := newIntegrationFixture(t)
	f.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle,restrictions,created_at)
 SELECT 'acc_'||lpad(n::text,4,'0'),'list'||lpad(n::text,4,'0'),'owner'||n||'@example.com','list'||n||'.example.com','basic',
 CASE n%6 WHEN 0 THEN 'ready' WHEN 1 THEN 'ready' WHEN 2 THEN 'provisioning' WHEN 3 THEN 'deleting' WHEN 4 THEN 'failed' ELSE 'deleted' END,
 CASE WHEN n%6=0 THEN '[]'::jsonb ELSE '["admin_suspended"]'::jsonb END,
 '2026-01-01'::timestamptz + (n/10)*interval '1 second'
 FROM generate_series(1,237) n`)
	list := func(t *testing.T, query, key string) accountListResponse {
		t.Helper()
		return integrationJSON[accountListResponse](t, f.request(f.admin, "GET", "/api/v1/hosting-accounts"+query, key, "", "", 200))
	}
	t.Run("default_and_order", func(t *testing.T) {
		out := list(t, "", f.root)
		if len(out.Data) != 200 || out.Limit != 200 || out.Pagination != (accountListPagination{1, 200, 237, 2}) {
			t.Fatalf("bad default pagination: %+v, rows %d", out.Pagination, len(out.Data))
		}
		for i, a := range out.Data {
			if a.ID != fmt.Sprintf("acc_%04d", 237-i) {
				t.Fatalf("row %d: %s", i, a.ID)
			}
		}
		last := list(t, "?page=2", f.root)
		if len(last.Data) != 37 || last.Data[0].ID != "acc_0037" || last.Data[36].ID != "acc_0001" {
			t.Fatalf("bad last page: %+v", last)
		}
		all := list(t, "?status=all", f.root)
		if !reflect.DeepEqual(all, out) {
			t.Fatalf("status=all differs from unfiltered response: %+v", all)
		}
	})
	t.Run("page_boundaries", func(t *testing.T) {
		seen := map[string]bool{}
		for page := 1; page <= 5; page++ {
			out := list(t, fmt.Sprintf("?page=%d&per_page=50", page), f.root)
			if out.Pagination != (accountListPagination{page, 50, 237, 5}) || out.Limit != 50 {
				t.Fatalf("bad pagination: %+v", out)
			}
			for _, a := range out.Data {
				if seen[a.ID] {
					t.Fatalf("duplicate %s", a.ID)
				}
				seen[a.ID] = true
			}
		}
		if len(seen) != 237 {
			t.Fatalf("only %d accounts", len(seen))
		}
		out := list(t, "?page=1000000&per_page=200", f.root)
		if out.Data == nil || len(out.Data) != 0 || out.Pagination.Total != 237 {
			t.Fatalf("bad empty page: %+v", out)
		}
	})
	t.Run("exclusive_statuses", func(t *testing.T) {
		seen := map[string]bool{}
		for _, tc := range []struct {
			status string
			total  int64
		}{{"ready", 39}, {"suspended", 40}, {"provisioning", 80}, {"failed", 39}, {"deleted", 39}} {
			out := list(t, "?status="+tc.status+"&per_page=200", f.root)
			if out.Pagination.Total != tc.total || int64(len(out.Data)) != tc.total {
				t.Fatalf("%s: %+v rows=%d", tc.status, out.Pagination, len(out.Data))
			}
			for _, a := range out.Data {
				if seen[a.ID] {
					t.Fatalf("overlapping status %s", a.ID)
				}
				seen[a.ID] = true
			}
		}
		if len(seen) != 237 {
			t.Fatalf("status union=%d", len(seen))
		}
		out := list(t, "?status=provisioning&per_page=30&page=3", f.root)
		if len(out.Data) != 20 || out.Pagination != (accountListPagination{3, 30, 80, 3}) {
			t.Fatalf("filtered pagination: %+v", out)
		}
	})
	t.Run("literal_search_and_tenant_isolation", func(t *testing.T) {
		f.exec(`UPDATE accounts SET email=$1,username='LiteralName',hostname='literal-host.example.com' WHERE id='acc_0001'`, `MiXeD%_\marker@example.com`)
		for _, q := range []string{"mixed%_", "%", "_\\marker", "literalname", "LITERAL-HOST", "ACC_0001"} {
			out := list(t, "?q="+url.QueryEscape(q), f.root)
			if out.Pagination.Total != 1 || len(out.Data) != 1 || out.Data[0].ID != "acc_0001" {
				t.Fatalf("%q: %+v", q, out)
			}
		}
		key := f.key([]string{"hosting.read"}, "acc_0001")
		for _, query := range []string{"", "?status=all", "?q=acc_", "?status=suspended"} {
			out := list(t, query, key)
			if out.Pagination.Total != 1 || len(out.Data) != 1 || out.Data[0].ID != "acc_0001" {
				t.Fatalf("tenant %q: %+v", query, out)
			}
		}
		for _, query := range []string{"?q=acc_0002", "?status=ready", "?page=2"} {
			out := list(t, query, key)
			wantTotal := int64(0)
			if query == "?page=2" {
				wantTotal = 1
			}
			if out.Pagination.Total != wantTotal || out.Data == nil || len(out.Data) != 0 {
				t.Fatalf("tenant leaked %q: %+v", query, out)
			}
		}
		out := list(t, "?q=no-such-account", f.root)
		if !reflect.DeepEqual(out, accountListResponse{Data: []Account{}, Limit: 200, Pagination: accountListPagination{1, 200, 0, 0}}) {
			t.Fatalf("empty search: %+v", out)
		}
	})
	t.Run("authenticated_invalid_queries", func(t *testing.T) {
		for _, query := range []string{"page=0", "per_page=201", "status=deleting", "q=%FF", "q=" + strings.Repeat("a", 129), "q=%ZZ"} {
			w := f.request(f.admin, "GET", "/api/v1/hosting-accounts?"+query, f.root, "", "", 400)
			if w.Body.String() != "{\"code\":\"invalid_query\",\"error\":\"invalid query parameters\"}\n" {
				t.Fatalf("%q: %s", query, w.Body.String())
			}
		}
	})
}

type accountListCountTrace struct{ afterCount func(*pgx.Conn) }
type accountListCountContext struct{}

func (trace *accountListCountTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, accountListCountContext{}, strings.HasPrefix(data.SQL, "SELECT count(*) FROM accounts WHERE"))
}

func (trace *accountListCountTrace) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	if matched, _ := ctx.Value(accountListCountContext{}).(bool); matched && data.Err == nil {
		trace.afterCount(conn)
	}
}

func TestAccountListIntegrationSnapshot(t *testing.T) {
	f := newIntegrationFixture(t)
	f.exec(`INSERT INTO accounts(id,username,email,hostname,plan_name,lifecycle) VALUES ('snapshot','snapshot','snapshot@example.com','snapshot.example.com','basic','ready')`)
	conn, err := f.store.DB.Conn(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cfg *pgx.ConnConfig
	err = conn.Raw(func(raw any) error { cfg = raw.(*stdlib.Conn).Conn().Config().Copy(); return nil })
	conn.Close()
	if err != nil {
		t.Fatal(err)
	}
	called := false
	cfg.Tracer = &accountListCountTrace{afterCount: func(conn *pgx.Conn) {
		called = true
		var isolation, readOnly string
		if err := conn.QueryRow(f.ctx, `SELECT current_setting('transaction_isolation'),current_setting('transaction_read_only')`).Scan(&isolation, &readOnly); err != nil {
			t.Fatal(err)
		}
		if isolation != "repeatable read" || readOnly != "on" {
			t.Fatalf("transaction: %s, read_only=%s", isolation, readOnly)
		}
		// Delete after the count on another connection; the data query must retain the same snapshot.
		f.exec(`DELETE FROM accounts WHERE id='snapshot'`)
	}}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { db.Close() })
	s := &Server{Store: &Store{DB: db}, Role: "admin"}
	w := f.request(s.Handler(), "GET", "/api/v1/hosting-accounts", f.root, "", "", 200)
	out := integrationJSON[accountListResponse](t, w)
	if !called || out.Pagination.Total != 1 || len(out.Data) != 1 || out.Data[0].ID != "snapshot" {
		t.Fatalf("inconsistent snapshot: hook=%v response=%+v", called, out)
	}
	if f.count(`SELECT count(*) FROM accounts WHERE id='snapshot'`) != 0 {
		t.Fatal("concurrent deletion did not persist")
	}
}
