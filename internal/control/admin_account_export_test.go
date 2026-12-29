package control

import (
	"encoding/csv"
	"fmt"
	"strings"
	"testing"
)

func TestAccountCSVCellFormulaProtection(t *testing.T) {
	for _, value := range []string{"=1+1", "+SUM(A1)", "-1+1", "@SUM(A1)", "  =1", "\tplain", "\rplain", "\nplain"} {
		if accountCSVCell(value) != "'"+value {
			t.Fatalf("formula not guarded %q", value)
		}
	}
	for _, value := range []string{"", "owner@example.com", "Xin chào, world", "a-b", "abc\ndef"} {
		if accountCSVCell(value) != value {
			t.Fatalf("plain cell changed %q", value)
		}
	}
}

func TestIntegrationAdminAccountExportFiltersAndBoundary(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("csvowner")
	f.create("csvother")
	f.exec(`UPDATE accounts SET email='=1+1',restrictions='["admin_suspended"]',lifecycle='ready' WHERE id=$1`, aid)
	reader := f.key([]string{"hosting.read"}, "")
	bound := f.key([]string{"hosting.read"}, aid)
	denied := f.key([]string{"server.read"}, "")
	endpoint := "/api/v1/admin/accounts/export?q=csvowner&status=suspended"
	w := f.request(f.admin, "GET", endpoint, reader, "", "", 200)
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment;") || !strings.HasPrefix(w.Body.String(), "\xef\xbb\xbf") {
		t.Fatal("CSV headers or BOM missing")
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\xef\xbb\xbf"))).ReadAll()
	if err != nil || len(records) != 2 || records[1][1] != "csvowner" || records[1][3] != "'=1+1" || records[1][9] != "admin_suspended" {
		t.Fatalf("wrong filtered CSV: %v %v", records, err)
	}
	f.request(f.admin, "GET", endpoint, bound, "", "", 403)
	f.request(f.admin, "GET", endpoint, denied, "", "", 403)
	f.request(f.user, "GET", endpoint, bound, "", "", 404)
	for _, query := range []string{"?q=a&q=b", "?status=nope", "?page=1", "?per_page=1", "?unexpected=true", "?q=%00"} {
		f.request(f.admin, "GET", "/api/v1/admin/accounts/export"+query, reader, "", "", 400)
	}
	w = f.request(f.admin, "GET", "/api/v1/admin/accounts/export?q=doesnotexist", reader, "", "", 200)
	records, err = csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\xef\xbb\xbf"))).ReadAll()
	if err != nil || len(records) != 1 {
		t.Fatal("empty export must have headers only")
	}
	for i := 0; i < 27; i++ {
		f.create(fmt.Sprintf("csvbulk%02d", i))
	}
	w = f.request(f.admin, "GET", "/api/v1/admin/accounts/export?q=csvbulk", reader, "", "", 200)
	records, err = csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\xef\xbb\xbf"))).ReadAll()
	if err != nil || len(records) != 28 {
		t.Fatalf("export must include all filtered pages, got %d records: %v", len(records), err)
	}
	for _, record := range records[1:] {
		if !strings.HasPrefix(record[1], "csvbulk") {
			t.Fatal("export leaked outside the selected filter")
		}
	}
}
