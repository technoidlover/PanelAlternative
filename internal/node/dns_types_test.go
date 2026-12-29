package node

import (
	"github.com/miekg/dns"
	"strings"
	"testing"
)

func dnsTestZone() DNSZone {
	return DNSZone{Name: "example.test", PrimaryNS: "ns.provider.test", Hostmaster: "hostmaster.example.test", Serial: 1, Records: []DNSRecord{{Name: "@", Type: "NS", TTL: 300, Value: "ns.provider.test"}, {Name: "www", Type: "A", TTL: 300, Value: "192.0.2.4"}}}
}
func TestDNSNormalizeRejectsInjectionAndInvalidRRsets(t *testing.T) {
	cases := []struct {
		name   string
		change func(*DNSZone)
	}{
		{"path", func(z *DNSZone) { z.Name = "../../named.conf" }},
		{"uppercase", func(z *DNSZone) { z.Name = "Example.test" }},
		{"directive owner", func(z *DNSZone) { z.Records[1].Name = "$INCLUDE /etc/passwd" }},
		{"foreign owner", func(z *DNSZone) { z.Records[1].Name = "other.test." }},
		{"newline", func(z *DNSZone) { z.Records[1].Value = "192.0.2.4\n$INCLUDE secret" }},
		{"family", func(z *DNSZone) { z.Records[1].Value = "2001:db8::1" }},
		{"unknown type", func(z *DNSZone) { z.Records[1].Type = "SOA" }},
		{"TTL", func(z *DNSZone) { z.Records[1].TTL = 604801 }},
		{"missing NS", func(z *DNSZone) { z.Records = z.Records[1:] }},
		{"MX priority", func(z *DNSZone) { z.Records[1].Type = "MX"; z.Records[1].Value = "mail.example.test" }},
		{"IP NS", func(z *DNSZone) { z.PrimaryNS = "192.0.2.1" }},
		{"duplicate", func(z *DNSZone) { z.Records = append(z.Records, z.Records[1]) }},
		{"rrset TTL", func(z *DNSZone) { r := z.Records[1]; r.TTL++; r.Value = "192.0.2.5"; z.Records = append(z.Records, r) }},
		{"CNAME coexist", func(z *DNSZone) {
			z.Records = append(z.Records, DNSRecord{Name: "www", Type: "CNAME", TTL: 300, Value: "target.example.test"})
		}},
		{"CNAME cycle", func(z *DNSZone) {
			z.Records = []DNSRecord{z.Records[0], {Name: "one", Type: "CNAME", Value: "two.example.test"}, {Name: "two", Type: "CNAME", Value: "one.example.test"}}
		}},
		{"excess records", func(z *DNSZone) {
			for len(z.Records) <= DNSMaxRecords {
				z.Records = append(z.Records, z.Records[1])
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			z := dnsTestZone()
			tc.change(&z)
			if _, err := NormalizeDNSZone(z); err == nil {
				t.Fatal("accepted unsafe zone")
			}
		})
	}
}
func TestDNSCanonicalVersionAndTypedRendering(t *testing.T) {
	z := dnsTestZone()
	priority := uint16(10)
	txt := `\"; $INCLUDE /etc/shadow ` + strings.Repeat("ấ", 130)
	z.Records = append(z.Records, DNSRecord{Name: "@", Type: "TXT", TTL: 300, Value: txt}, DNSRecord{Name: "@", Type: "MX", TTL: 300, Value: "mail.provider.test", Priority: &priority}, DNSRecord{Name: "v6", Type: "AAAA", TTL: 0, Value: "2001:db8::1"}, DNSRecord{Name: "alias", Type: "CNAME", TTL: 300, Value: "www.example.test"})
	a, err := NormalizeDNSZone(z)
	if err != nil {
		t.Fatal(err)
	}
	z.Records[0], z.Records[1] = z.Records[1], z.Records[0]
	b, err := NormalizeDNSZone(z)
	if err != nil || DNSZoneVersion(a) != DNSZoneVersion(b) {
		t.Fatal("unstable canonical hash", err)
	}
	parser := dns.NewZoneParser(strings.NewReader(string(RenderDNSZone(a))), a.Name+".", "fixture")
	count := 0
	found := false
	for rr, ok := parser.Next(); ok; rr, ok = parser.Next() {
		count++
		if _, ok := rr.(*dns.TXT); ok {
			wire := make([]byte, 4096)
			end, err := dns.PackRR(rr, wire, 0, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			_, off, err := dns.UnpackDomainName(wire, 0)
			if err != nil {
				t.Fatal(err)
			}
			raw := ""
			for p := off + 10; p < end; {
				n := int(wire[p])
				p++
				raw += string(wire[p : p+n])
				p += n
			}
			found = raw == txt
		}
	}
	if parser.Err() != nil || count != len(a.Records)+1 || !found {
		t.Fatalf("render roundtrip count=%d txt=%v error=%v\n%s", count, found, parser.Err(), RenderDNSZone(a))
	}
}

func TestDNSReadbackRequiresAuthoritativeMatchingSerial(t *testing.T) {
	q := new(dns.Msg)
	q.SetQuestion("example.test.", dns.TypeSOA)
	base := new(dns.Msg)
	base.SetReply(q)
	base.Authoritative = true
	base.Answer = []dns.RR{&dns.SOA{Hdr: dns.RR_Header{Name: "example.test.", Rrtype: dns.TypeSOA, Class: dns.ClassINET}, Serial: 7}}
	if !validDNSReadback(base, "example.test", 7, true) || validDNSReadback(base, "example.test", 6, true) || validDNSReadback(base, "example.test", 7, false) {
		t.Fatal("serial or deletion readback invalid")
	}
	for _, change := range []func(*dns.Msg){func(m *dns.Msg) { m.Authoritative = false }, func(m *dns.Msg) { m.Truncated = true }, func(m *dns.Msg) { m.Rcode = dns.RcodeServerFailure }, func(m *dns.Msg) { m.Question[0].Name = "foreign.test." }, func(m *dns.Msg) { m.Question[0].Qtype = dns.TypeA }, func(m *dns.Msg) { m.Response = false }} {
		m := base.Copy()
		change(m)
		if validDNSReadback(m, "example.test", 7, true) {
			t.Fatal("accepted malformed/unconfirmed response")
		}
	}
	removed := base.Copy()
	removed.Answer = nil
	removed.Authoritative = false
	removed.Rcode = dns.RcodeRefused
	if !validDNSReadback(removed, "example.test", 0, false) {
		t.Fatal("refused deleted zone not recognized")
	}
	removed.Rcode = dns.RcodeServerFailure
	if validDNSReadback(removed, "example.test", 0, false) {
		t.Fatal("SERVFAIL claimed deletion")
	}
	parent := base.Copy()
	parent.Answer = nil
	parent.Ns = []dns.RR{&dns.SOA{Hdr: dns.RR_Header{Name: "test.", Rrtype: dns.TypeSOA, Class: dns.ClassINET}, Serial: 2}}
	parent.Rcode = dns.RcodeNameError
	if !validDNSReadback(parent, "example.test", 0, false) {
		t.Fatal("parent readback after child deletion rejected")
	}
}
