package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/miekg/dns"
)

func TestNormalizedDNSLookup(t *testing.T) {
	max := strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)
	for _, domain := range []string{"Example.COM.", "_dmarc.example.com", "selector._domainkey.example.com", "a-b.example", "a_b.example", "999.0.0.example", "999.0.0.1.example", "1.2.3", max} {
		got, typ, err := normalizedDNSLookup(domain, "")
		if err != nil || got != strings.ToLower(strings.TrimSuffix(domain, ".")) || typ != "ALL" {
			t.Errorf("normalize %q = %q, %q, %v", domain, got, typ, err)
		}
	}
	for _, domain := range []string{"", ".", "localhost", "a..com", "a.com..", " a.com", "a.com ", "https://a.com", "a.com/path", "a.com:53", "127.0.0.1", "127.0.0.1.", "::1", "[::1]", "*.example.com", "é.example", "a.例子", "a\x00.com", "a\n.com", "a\t.com", "a\x7f.com", "-a.com", "a-.com", "a\\046b.com", strings.Repeat("a", 64) + ".com", max + "x"} {
		if _, _, err := normalizedDNSLookup(domain, "A"); err == nil {
			t.Errorf("accepted %q", domain)
		}
	}
	for _, typ := range []string{"ALL", "a", "AAAA", "MX", "CNAME", "NS", "TXT", "SOA", "CAA"} {
		_, got, err := normalizedDNSLookup("example.com", typ)
		if err != nil || got != strings.ToUpper(typ) {
			t.Errorf("type %q = %q, %v", typ, got, err)
		}
	}
	for _, domain := range []string{"999.0.0.1", "999.0.0.1.", "01.002.3.4", "1234.5678.9.0", "0.0.0.0"} {
		if _, _, err := normalizedDNSLookup(domain, "A"); err == nil {
			t.Errorf("accepted IPv4-like domain %q", domain)
		}
	}
	for _, typ := range []string{"ANY", "A ", " A", "AXFR", "1", "A\n"} {
		if _, _, err := normalizedDNSLookup("example.com", typ); err == nil {
			t.Errorf("accepted type %q", typ)
		}
	}
}

func TestDNSResolverAddresses(t *testing.T) {
	got := dnsResolverAddresses([]string{"resolver.example", "127.0.0.1:9999", "1.1.1.1", "2001:db8::1", "8.8.8.8"})
	want := []string{"1.1.1.1:53", "[2001:db8::1]:53"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("addresses = %v", got)
	}
}

// Bind TCP and UDP to the same ephemeral loopback port; every listener and
// serving goroutine has bounded cleanup, including failure during startup.
func dnsFakeServer(t *testing.T, handler dns.HandlerFunc) string {
	t.Helper()
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udp, err := net.ListenPacket("udp4", tcp.Addr().String())
	if err != nil {
		_ = tcp.Close()
		t.Fatal(err)
	}
	for _, server := range []*dns.Server{{Listener: tcp, Handler: handler}, {PacketConn: udp, Handler: handler}} {
		ready := make(chan struct{})
		done := make(chan error, 1)
		server.NotifyStartedFunc = func() { close(ready) }
		go func() { done <- server.ActivateAndServe() }()
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = server.ShutdownContext(ctx)
			if server.Listener != nil {
				_ = server.Listener.Close()
			}
			if server.PacketConn != nil {
				_ = server.PacketConn.Close()
			}
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("fake server: %v", err)
				}
			case <-time.After(time.Second):
				t.Error("fake server did not stop")
			}
		})
		select {
		case <-ready:
		case err := <-done:
			t.Fatalf("fake server startup: %v", err)
		case <-time.After(time.Second):
			t.Fatal("fake server startup timed out")
		}
	}
	return tcp.Addr().String()
}

func dnsTestRR(t *testing.T, text string) dns.RR {
	t.Helper()
	rr, err := dns.NewRR(text)
	if err != nil {
		t.Fatal(err)
	}
	return rr
}

func TestDNSLookupResults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rcode   int
		answers []dns.RR
		status  string
	}{
		{"success", dns.RcodeSuccess, []dns.RR{dnsTestRR(t, "example.com. 60 IN A 192.0.2.1")}, "answer"},
		{"empty", dns.RcodeSuccess, nil, "no_records"},
		{"nxdomain", dns.RcodeNameError, nil, "nxdomain"},
		{"nxdomain_cname", dns.RcodeNameError, []dns.RR{dnsTestRR(t, "example.com. 60 IN CNAME alias.example.com."), dnsTestRR(t, "alias.example.com. 30 IN CNAME missing.example.com.")}, "nxdomain"},
		{"servfail", dns.RcodeServerFailure, nil, "dns_error"},
		{"servfail_cname", dns.RcodeServerFailure, []dns.RR{dnsTestRR(t, "example.com. 60 IN CNAME unavailable.example.com.")}, "dns_error"},
		{"refused", dns.RcodeRefused, nil, "dns_error"},
		{"cname", dns.RcodeSuccess, []dns.RR{dnsTestRR(t, "example.com. 60 IN CNAME target.example.com."), dnsTestRR(t, "target.example.com. 30 IN A 192.0.2.2")}, "answer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
				calls.Add(1)
				m := new(dns.Msg)
				m.SetReply(r)
				m.Rcode = tc.rcode
				m.Answer = tc.answers
				m.Ns = []dns.RR{dnsTestRR(t, "example.com. 50 IN NS ns.example.com.")}
				m.Extra = []dns.RR{dnsTestRR(t, "ns.example.com. 50 IN A 192.0.2.3")}
				_ = w.WriteMsg(m)
			})
			result, err := lookupDNSWithServers(context.Background(), "Example.COM.", "a", []string{server, server})
			if err != nil {
				t.Fatal(err)
			}
			if calls.Load() != 1 {
				t.Fatalf("retried a DNS response: %d", calls.Load())
			}
			if result.Domain != "example.com" || result.QueryType != "A" {
				t.Fatalf("result = %+v", result)
			}
			if _, err := time.Parse(time.RFC3339, result.QueriedAt); err != nil || !strings.HasSuffix(result.QueriedAt, "Z") {
				t.Fatalf("timestamp %q", result.QueriedAt)
			}
			q := result.Queries[0]
			if q.Status != tc.status || q.Rcode != dns.RcodeToString[tc.rcode] || q.Type != "A" || q.Truncated || q.Records == nil || len(q.Records) != len(tc.answers) {
				t.Fatalf("query = %+v", q)
			}
			for i, rr := range tc.answers {
				if q.Records[i].Text != rr.String() || q.Records[i].Name != rr.Header().Name || q.Records[i].TTL != rr.Header().Ttl || q.Records[i].Type != dns.TypeToString[rr.Header().Rrtype] {
					t.Fatalf("record = %+v", q.Records[i])
				}
			}
			encoded, _ := json.Marshal(result)
			if strings.Contains(string(encoded), "null") {
				t.Fatalf("null array: %s", encoded)
			}
		})
	}
}

func TestDNSLookupALLOrder(t *testing.T) {
	seen := make(chan uint16, 3)
	server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		seen <- r.Question[0].Qtype
		m := new(dns.Msg)
		m.SetReply(r)
		_ = w.WriteMsg(m)
	})
	result, err := lookupDNSWithServers(context.Background(), "example.com", "", []string{server})
	if err != nil {
		t.Fatal(err)
	}
	for i, typ := range []string{"A", "AAAA", "MX"} {
		if result.Queries[i].Type != typ || <-seen != dns.StringToType[typ] {
			t.Fatalf("ALL order = %+v", result.Queries)
		}
	}
}

func TestDNSLookupCaseInsensitiveQuestion(t *testing.T) {
	server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Question[0].Name = "ExAmPlE.CoM."
		_ = w.WriteMsg(m)
	})
	result, err := lookupDNSWithServers(context.Background(), "example.com", "A", []string{server})
	if err != nil || len(result.Queries) != 1 || result.Queries[0].Status != "no_records" {
		t.Fatalf("case-insensitive question: %+v, %v", result, err)
	}
}

func TestDNSLookupCappedMixedRecordTypesAndEscapedNames(t *testing.T) {
	// Answer owner names need not obey lookup-input policy. Wire-valid names
	// containing control bytes are represented with literal decimal escapes.
	answers := []dns.RR{
		dnsTestRR(t, `example.com. 60 IN CNAME escaped\010\000.example.com.`),
		dnsTestRR(t, `escaped\010\000.example.com. 30 IN A 192.0.2.1`),
		dnsTestRR(t, `escaped\010\000.example.com. 30 IN TYPE65400 \# 2 abcd`),
	}
	for len(answers) < 65 {
		answers = append(answers, dnsTestRR(t, "example.com. 60 IN A 192.0.2.2"))
	}
	server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Answer = answers
		_ = w.WriteMsg(m)
	})
	result, err := lookupDNSWithServers(context.Background(), "example.com", "A", []string{server})
	if err != nil {
		t.Fatal(err)
	}
	q := result.Queries[0]
	if !q.Truncated || len(q.Records) != 64 {
		t.Fatalf("capped result: %+v", q)
	}
	for i, typ := range []string{"CNAME", "A", "TYPE65400"} {
		rr := q.Records[i]
		if rr.Type != typ || rr.Name != answers[i].Header().Name || rr.Text != answers[i].String() {
			t.Fatalf("record type/name/text mismatch: %+v", rr)
		}
		for _, value := range []string{rr.Name, rr.Text} {
			for _, r := range value {
				if unicode.IsControl(r) && r != '\t' {
					t.Fatalf("unescaped control %U in %q", r, value)
				}
			}
		}
	}
	if q.Records[1].Name != `escaped\010\000.example.com.` {
		t.Fatalf("escaped owner name: %q", q.Records[1].Name)
	}
}

func TestDNSLookupTCPFallback(t *testing.T) {
	for _, truncatedTCP := range []bool{false, true} {
		t.Run(fmt.Sprint(truncatedTCP), func(t *testing.T) {
			var udpCalls, tcpCalls atomic.Int32
			server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
				m := new(dns.Msg)
				m.SetReply(r)
				if w.LocalAddr().Network() == "udp" {
					udpCalls.Add(1)
					m.Truncated = true
				} else {
					tcpCalls.Add(1)
					m.Truncated = truncatedTCP
					m.Answer = []dns.RR{dnsTestRR(t, "example.com. 60 IN A 192.0.2.1")}
				}
				_ = w.WriteMsg(m)
			})
			result, err := lookupDNSWithServers(context.Background(), "example.com", "A", []string{server, server})
			if (err != nil) != truncatedTCP {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if udpCalls.Load() != 1 || tcpCalls.Load() != 1 {
				t.Fatalf("UDP=%d TCP=%d", udpCalls.Load(), tcpCalls.Load())
			}
			if err == nil && result.Queries[0].Truncated {
				t.Fatal("TCP success marked cropped")
			}
		})
	}
}

func TestDNSLookupRejectsMalformedReplies(t *testing.T) {
	for _, mutation := range []string{"qr", "opcode", "id", "name", "type", "class", "no_question", "extra_question", "wire"} {
		t.Run(mutation, func(t *testing.T) {
			var calls atomic.Int32
			server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
				calls.Add(1)
				m := new(dns.Msg)
				m.SetReply(r)
				switch mutation {
				case "qr":
					m.Response = false
				case "opcode":
					m.Opcode = dns.OpcodeStatus
				case "id":
					m.Id++
				case "name":
					m.Question[0].Name = "other.example."
				case "type":
					m.Question[0].Qtype = dns.TypeTXT
				case "class":
					m.Question[0].Qclass = dns.ClassCHAOS
				case "no_question":
					m.Question = nil
				case "extra_question":
					m.Question = append(m.Question, m.Question[0])
				case "wire":
					_, _ = w.Write([]byte{1, 2, 3})
					return
				}
				_ = w.WriteMsg(m)
			})
			if _, err := lookupDNSWithServers(context.Background(), "example.com", "A", []string{server, server}); err == nil {
				t.Fatal("accepted malformed response")
			}
			if calls.Load() != 1 {
				t.Fatalf("retried malformed response: %d", calls.Load())
			}
		})
	}
}

func TestDNSLookupTimeoutAndCancellation(t *testing.T) {
	for _, cancelEarly := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelEarly), func(t *testing.T) {
			seen := make(chan struct{}, 1)
			server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
				select {
				case seen <- struct{}{}:
				default:
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			done := make(chan error, 1)
			start := time.Now()
			go func() { _, err := lookupDNSWithServers(ctx, "example.com", "ALL", []string{server}); done <- err }()
			select {
			case <-seen:
			case <-time.After(time.Second):
				t.Fatal("no query")
			}
			if cancelEarly {
				cancel()
			}
			select {
			case err := <-done:
				if cancelEarly {
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("error = %v, want context cancellation", err)
					}
				} else {
					// The socket deadline can fire just before the context timer;
					// both errors represent the same bounded timeout.
					var timeout net.Error
					if !errors.Is(err, context.DeadlineExceeded) && !(errors.As(err, &timeout) && timeout.Timeout()) {
						t.Fatalf("error = %v, want context deadline or network timeout", err)
					}
				}
			case <-time.After(time.Second):
				t.Fatal("lookup did not stop")
			}
			if time.Since(start) > time.Second {
				t.Fatal("cancellation was slow")
			}
		})
	}
}

func TestDNSLookupRetriesOnlyTransportFailure(t *testing.T) {
	var firstCalls, secondCalls atomic.Int32
	first := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) { firstCalls.Add(1) })
	second := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		secondCalls.Add(1)
		m := new(dns.Msg)
		m.SetReply(r)
		_ = w.WriteMsg(m)
	})
	start := time.Now()
	result, err := lookupDNSWithServers(context.Background(), "example.com", "A", []string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if firstCalls.Load() != 1 || secondCalls.Load() != 1 || result.Queries[0].Status != "no_records" {
		t.Fatalf("calls %d/%d, result %+v", firstCalls.Load(), secondCalls.Load(), result)
	}
	if elapsed := time.Since(start); elapsed < 1500*time.Millisecond || elapsed > 4*time.Second {
		t.Fatalf("exchange bound: %v", elapsed)
	}
}

func TestDNSLookupAnswerLimitsAndTXT(t *testing.T) {
	for _, tc := range []string{"crop", "txt", "oversize", "oversize_after_crop"} {
		t.Run(tc, func(t *testing.T) {
			answers := make([]dns.RR, 0)
			if tc == "crop" || tc == "oversize_after_crop" {
				for i := 0; i < 65; i++ {
					answers = append(answers, dnsTestRR(t, fmt.Sprintf("example.com. 60 IN A 192.0.2.%d", i)))
				}
			}
			if tc == "txt" {
				answers = append(answers, &dns.TXT{Hdr: dns.RR_Header{Name: "example.com.", Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 60}, Txt: []string{"quote\" slash\\ newline\n tab\t nul\x00"}})
			}
			if strings.HasPrefix(tc, "oversize") {
				chunks := make([]string, 17)
				for i := range chunks {
					chunks[i] = strings.Repeat("x", 250)
				}
				answers = append(answers, &dns.TXT{Hdr: dns.RR_Header{Name: "example.com.", Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 60}, Txt: chunks})
			}
			server := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
				m := new(dns.Msg)
				m.SetReply(r)
				m.Answer = answers
				_ = w.WriteMsg(m)
			})
			result, err := lookupDNSWithServers(context.Background(), "example.com", "TXT", []string{server})
			if strings.HasPrefix(tc, "oversize") {
				if err == nil {
					t.Fatal("accepted oversized record")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			q := result.Queries[0]
			if tc == "crop" {
				if !q.Truncated || len(q.Records) != 64 {
					t.Fatalf("crop = %+v", q)
				}
				return
			}
			if q.Records[0].Text != answers[0].String() {
				t.Fatalf("TXT changed: %q", q.Records[0].Text)
			}
			for _, r := range q.Records[0].Text {
				if unicode.IsControl(r) && r != '\t' {
					t.Fatalf("unescaped control %U", r)
				}
			}
		})
	}
}

func TestDNSLookupInvalidInputAndNoResolvers(t *testing.T) {
	for _, tc := range []struct {
		domain, typ string
		servers     []string
	}{{"example.com", "A", nil}, {"https://example.com", "A", []string{"127.0.0.1:1"}}, {"example.com", "ANY", []string{"127.0.0.1:1"}}} {
		if _, err := lookupDNSWithServers(context.Background(), tc.domain, tc.typ, tc.servers); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

// Embed the RR interface so serializer boundary validation can be exercised
// independently of miekg/dns escaping unsafe bytes during wire decoding.
type dnsTextTestRR struct {
	dns.RR
	text string
}

func (r dnsTextTestRR) String() string { return r.text }

func TestDNSRecordTextValidation(t *testing.T) {
	rr := dnsTestRR(t, "example.com. 60 IN A 192.0.2.1")
	for _, tc := range []struct {
		text  string
		valid bool
	}{
		{strings.Repeat("x", 4096), true},
		{strings.Repeat("x", 4097), false},
		{"header\tvalue", true},
		{"bad\nvalue", false},
		{"bad\rvalue", false},
		{"bad\x00value", false},
		{"bad\x7fvalue", false},
		{"bad\u0085value", false},
		{"bad\xffvalue", false},
	} {
		_, err := dnsQueryResult("A", &dns.Msg{Answer: []dns.RR{dnsTextTestRR{RR: rr, text: tc.text}}})
		if (err == nil) != tc.valid {
			t.Errorf("text length %d: valid=%v err=%v", len(tc.text), tc.valid, err)
		}
	}
	for _, name := range []string{"example.com", strings.Repeat("a", 64) + ".com."} {
		invalid := dns.Copy(rr)
		invalid.Header().Name = name
		if _, err := dnsQueryResult("A", &dns.Msg{Answer: []dns.RR{invalid}}); err == nil {
			t.Errorf("accepted record name %q", name)
		}
	}
	answers := make([]dns.RR, 64)
	for i := range answers {
		answers[i] = rr
	}
	q, err := dnsQueryResult("A", &dns.Msg{Answer: answers})
	if err != nil || q.Truncated || len(q.Records) != 64 {
		t.Fatalf("exact limit: %+v, %v", q, err)
	}
}

func TestDNSLookupTotalDeadline(t *testing.T) {
	var stalledCalls atomic.Int32
	stalled := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) { stalledCalls.Add(1) })
	fast := dnsFakeServer(t, func(w dns.ResponseWriter, r *dns.Msg) { m := new(dns.Msg); m.SetReply(r); _ = w.WriteMsg(m) })
	start := time.Now()
	result, err := lookupDNSWithServers(context.Background(), "example.com", "ALL", []string{stalled, fast})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("total deadline error = %v", err)
	}
	if len(result.Queries) != 2 || stalledCalls.Load() != 3 {
		t.Fatalf("deadline result = %+v, stalled=%d", result, stalledCalls.Load())
	}
	if elapsed := time.Since(start); elapsed < 4500*time.Millisecond || elapsed > 6*time.Second {
		t.Fatalf("total duration = %v", elapsed)
	}
}
