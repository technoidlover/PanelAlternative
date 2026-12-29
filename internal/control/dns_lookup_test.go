package control

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestIntegrationDNSLookupAccountBoundaryAndInput(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("dnsowner")
	other, _ := f.create("dnsother")
	reader := f.key([]string{"hosting.read"}, aid)
	denied := f.key([]string{"hosting.files.read"}, aid)
	calls := 0
	server := &Server{Store: f.store, Role: "user", DNSLookup: func(ctx context.Context, domain, kind string) (DNSLookupResult, error) {
		calls++
		if domain != "example.com" || kind != "NS" {
			t.Fatalf("not normalized %q %q", domain, kind)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 5*time.Second {
			t.Fatal("missing DNS deadline")
		}
		return DNSLookupResult{Domain: domain, QueryType: kind, QueriedAt: time.Now().UTC().Format(time.RFC3339), Queries: []DNSQueryResult{{Type: kind, Rcode: "NOERROR", Status: "answer", Records: []DNSRecord{{Name: "example.com.", Type: "NS", TTL: 60, Text: "example.com.\t60\tIN\tNS\tns.example.com."}}}}}, nil
	}}
	h := server.Handler()
	base := "/api/v1/hosting-accounts/" + aid + "/dns/lookup"
	w := f.request(h, "GET", base+"?domain=EXAMPLE.COM.&type=ns", reader, "", "", 200)
	result := integrationJSON[DNSLookupResult](t, w)
	if result.Domain != "example.com" || result.Queries[0].Records[0].Type != "NS" {
		t.Fatal("wrong DNS output")
	}
	f.request(h, "GET", base+"?domain=example.com&type=NS", denied, "", "", 403)
	f.request(h, "GET", "/api/v1/hosting-accounts/"+other+"/dns/lookup?domain=example.com&type=NS", reader, "", "", 404)
	for _, query := range []string{"", "?domain=https%3A%2F%2Fexample.com", "?domain=127.0.0.1", "?domain=example.com&type=ANY", "?domain=example.com&domain=other.com", "?domain=example.com&type=A&type=MX", "?domain=example.com&resolver=127.0.0.1", "?domain=example.com;type=A", "?domain=%FF", "?domain=example.com%0A"} {
		f.request(h, "GET", base+query, reader, "", "", 400)
	}
	f.request(h, "GET", base+"?domain=example.com&type=NS", reader, "", `{"resolver":"127.0.0.1"}`, 400)
	f.exec(`UPDATE accounts SET lifecycle='ready',restrictions='["admin_suspended"]' WHERE id=$1`, aid)
	f.request(h, "GET", base+"?domain=example.com&type=NS", reader, "", "", 200)
	for _, state := range []string{"deleting", "deleted"} {
		f.exec(`UPDATE accounts SET lifecycle=$2 WHERE id=$1`, aid, state)
		f.request(h, "GET", base+"?domain=example.com&type=NS", reader, "", "", 404)
	}
	if calls != 2 {
		t.Fatalf("DNS network invoked for denied/invalid requests: %d", calls)
	}
	if f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action LIKE '%dns%'`, aid) != 0 {
		t.Fatal("read-only diagnostic added mutation audit")
	}
}

func TestIntegrationDNSLookupFailuresAndCapacity(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("dnsfail")
	reader := f.key([]string{"hosting.read"}, aid)
	base := "/api/v1/hosting-accounts/" + aid + "/dns/lookup?domain=example.com&type=A"
	failure := errors.New("private resolver path must not leak")
	server := &Server{Store: f.store, Role: "user", DNSLookup: func(context.Context, string, string) (DNSLookupResult, error) { return DNSLookupResult{}, failure }}
	h := server.Handler()
	for _, entry := range []struct {
		err    error
		status int
		code   string
	}{{failure, 502, "dns_unavailable"}, {context.DeadlineExceeded, 504, "dns_timeout"}, {context.Canceled, 408, "request_cancelled"}} {
		failure = entry.err
		w := f.request(h, "GET", base, reader, "", "", entry.status)
		if !strings.Contains(w.Body.String(), entry.code) || strings.Contains(w.Body.String(), "private resolver") {
			t.Fatal("wrong failure contract")
		}
	}
	for i := 0; i < cap(dnsLookupSlots); i++ {
		dnsLookupSlots <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(dnsLookupSlots); i++ {
			<-dnsLookupSlots
		}
	}()
	f.request(h, http.MethodGet, base, reader, "", "", 429)
}
