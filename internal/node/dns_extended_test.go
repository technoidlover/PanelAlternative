package node

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

func dnsU16(v uint16) *uint16 { return &v }
func dnsU8(v uint8) *uint8    { return &v }

func TestDNSSRVCaaRoundtripAndCanonicalVersion(t *testing.T) {
	z := dnsTestZone()
	z.Records = append(z.Records,
		DNSRecord{Name: "_sip._tcp", Type: "SRV", TTL: 600, Value: "www.example.test", Priority: dnsU16(10), Weight: dnsU16(20), Port: dnsU16(5060)},
		DNSRecord{Name: "_unavailable._tcp", Type: "SRV", TTL: 0, Value: ".", Priority: dnsU16(0), Weight: dnsU16(0), Port: dnsU16(0)},
		DNSRecord{Name: "@", Type: "CAA", TTL: 600, Value: `ca.example; accounturi=https://ca.example/a\123; note="literal"`, Flags: dnsU8(128), Tag: "issue"},
	)
	a, err := NormalizeDNSZone(z)
	if err != nil {
		t.Fatal(err)
	}
	before := DNSZoneVersion(a)
	raw := RenderDNSZone(a)
	parser := dns.NewZoneParser(strings.NewReader(string(raw)), "", "")
	srv, caa := 0, 0
	for rr, ok := parser.Next(); ok; rr, ok = parser.Next() {
		wire := make([]byte, 4096)
		end, err := dns.PackRR(rr, wire, 0, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		decoded, _, err := dns.UnpackRR(wire[:end], 0)
		if err != nil {
			t.Fatal(err)
		}
		switch r := decoded.(type) {
		case *dns.SRV:
			srv++
			if r.Target != "." && (r.Target != "www.example.test." || r.Port != 5060 || r.Weight != 20 || r.Priority != 10) {
				t.Fatal("SRV wire mismatch", r)
			}
		case *dns.CAA:
			caa++
			// Value uses DNS presentation escapes; unpack to bytes after tag.
			_, off, err := dns.UnpackDomainName(wire, 0)
			if err != nil {
				t.Fatal(err)
			}
			data := wire[off+10 : end]
			if r.Flag != 128 || r.Tag != "issue" || string(data[2+int(data[1]):]) != z.Records[4].Value {
				t.Fatal("CAA wire changed literal bytes", r)
			}
		}
	}
	if parser.Err() != nil || srv != 2 || caa != 1 {
		t.Fatal("typed render failed", parser.Err(), string(raw))
	}
	a.Records[0], a.Records[1] = a.Records[1], a.Records[0]
	b, err := NormalizeDNSZone(a)
	if err != nil || before != DNSZoneVersion(b) {
		t.Fatal("unstable version", err)
	}
}

func TestDNSExtendedRecordFieldBoundaries(t *testing.T) {
	valid := DNSRecord{Name: "_sip._tcp", Type: "SRV", TTL: 300, Value: "www.example.test", Priority: dnsU16(0), Weight: dnsU16(65535), Port: dnsU16(65535)}
	for _, tc := range []struct {
		name   string
		change func(*DNSRecord)
	}{
		{"missing priority", func(r *DNSRecord) { r.Priority = nil }},
		{"missing weight", func(r *DNSRecord) { r.Weight = nil }},
		{"missing port", func(r *DNSRecord) { r.Port = nil }},
		{"IP target", func(r *DNSRecord) { r.Value = "192.0.2.4" }},
		{"relative target", func(r *DNSRecord) { r.Value = "www" }},
		{"CAA props on SRV", func(r *DNSRecord) { r.Flags = dnsU8(0) }},
		{"port on A", func(r *DNSRecord) { r.Type = "A"; r.Value = "192.0.2.4"; r.Priority = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			z := dnsTestZone()
			r := valid
			tc.change(&r)
			z.Records = append(z.Records, r)
			if _, err := NormalizeDNSZone(z); err == nil {
				t.Fatal("invalid record accepted")
			}
		})
	}
	for _, tag := range []string{"", "issue;", "issue\n", "issue wild", strings.Repeat("a", 16)} {
		z := dnsTestZone()
		z.Records = append(z.Records, DNSRecord{Name: "@", Type: "CAA", TTL: 300, Value: "ca.example", Flags: dnsU8(0), Tag: tag})
		if _, err := NormalizeDNSZone(z); err == nil {
			t.Fatal("invalid CAA tag accepted", tag)
		}
	}
	z := dnsTestZone()
	z.Records = append(z.Records, valid, DNSRecord{Name: "www", Type: "CNAME", TTL: 300, Value: "other.example"})
	z.Records = append(z.Records[:1], z.Records[2:]...)
	if _, err := NormalizeDNSZone(z); err == nil {
		t.Fatal("SRV CNAME target accepted")
	}
}

func TestDNSLegacyJSONVersionShapeUnchanged(t *testing.T) {
	z, err := NormalizeDNSZone(dnsTestZone())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(z)
	for _, field := range []string{"weight", "port", "flags", "tag"} {
		if strings.Contains(string(raw), `"`+field+`"`) {
			t.Fatal("legacy hash shape changed", string(raw))
		}
	}
	var copy DNSZone
	if err := json.Unmarshal(raw, &copy); err != nil || !reflect.DeepEqual(z, copy) || DNSZoneVersion(z) != DNSZoneVersion(copy) {
		t.Fatal("legacy replay mismatch", err)
	}
}
