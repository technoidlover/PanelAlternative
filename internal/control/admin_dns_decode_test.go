package control

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"hostingnative/internal/node"
)

func TestAdminDNSScopedJSONBudgetAndDuplicateFields(t *testing.T) {
	var good adminDNSInput
	padded := adminDNSCreateBody + strings.Repeat(" ", adminDNSBodyLimit-len(adminDNSCreateBody))
	for _, body := range []string{adminDNSCreateBody, padded} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		if !decodeAdminDNS(w, r, &good) {
			t.Fatalf("valid %d-byte DNS body rejected: %s", len(body), w.Body.String())
		}
	}
	for _, body := range []string{
		padded + " ", `null`, `[]`, `{} {}`, `{"name":"one.test","name":"two.test"}`, `{"name":"one.test","Name":"two.test"}`, `{"records":[{"name":"@","ttl":1,"ttl":2}]}`, `{"records":[{"ttl":1,"t\u0074l":2}]}`, `{"unexpected":true}`,
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		if decodeAdminDNS(w, r, new(adminDNSInput)) || w.Code != 400 {
			t.Fatalf("accepted malformed/oversized DNS body (%d bytes)", len(body))
		}
	}
	// Existing endpoints keep the generic 16 KiB budget.
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", strings.NewReader(padded))
	if decode(w, r, new(adminDNSInput)) {
		t.Fatal("changed shared decoder budget")
	}
}

func TestIntegrationAdminDNSLargeBodyReplayAndMigrationReadoption(t *testing.T) {
	f, h := adminDNSFixture(t)
	var in adminDNSInput
	if err := json.Unmarshal([]byte(adminDNSCreateBody), &in); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		in.Records = append(in.Records, node.DNSRecord{Name: "txt" + string(rune('a'+i/26)) + string(rune('a'+i%26)), Type: "TXT", TTL: 300, Value: strings.Repeat("x", 700)})
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 16384 || len(raw) > adminDNSBodyLimit {
		t.Fatalf("wrong fixture size: %d", len(raw))
	}
	first := f.request(h, "POST", "/api/v1/admin/dns/zones", f.root, "dns-large-json01", string(raw), 202)
	again := f.request(h, "POST", "/api/v1/admin/dns/zones", f.root, "dns-large-json01", string(raw), 202)
	if first.Body.String() != again.Body.String() {
		t.Fatal("large-body replay differs")
	}
	f.exec(AdminDNSSchemaSQL)
	f.exec(AdminDNSSchemaSQL)
	if f.count(`SELECT count(*) FROM admin_dns_zones`) != 1 || f.count(`SELECT count(*) FROM admin_dns_operations`) != 1 {
		t.Fatal("migration re-adoption changed retained DNS data")
	}
	duplicate := strings.Replace(string(raw), `"name":"example.test"`, `"name":"example.test","name":"other.test"`, 1)
	f.request(h, "POST", "/api/v1/admin/dns/zones", f.root, "dns-duplicate01", duplicate, 400)
}
