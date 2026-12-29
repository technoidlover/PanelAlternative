package node

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/miekg/dns"
)

const DNSMaxZones = 100
const DNSMaxRecords = 256
const DNSMaxZoneBytes = 65536

type DNSRecord struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	TTL      uint32  `json:"ttl"`
	Value    string  `json:"value"`
	Priority *uint16 `json:"priority,omitempty"`
	Weight   *uint16 `json:"weight,omitempty"`
	Port     *uint16 `json:"port,omitempty"`
	Flags    *uint8  `json:"flags,omitempty"`
	Tag      string  `json:"tag,omitempty"`
}
type DNSZone struct {
	Name       string      `json:"name"`
	PrimaryNS  string      `json:"primary_ns"`
	Hostmaster string      `json:"hostmaster"`
	Serial     uint32      `json:"serial"`
	Records    []DNSRecord `json:"records"`
}
type DNSApplyRequest struct {
	ID              string  `json:"id"`
	Action          string  `json:"action"`
	Zone            DNSZone `json:"zone"`
	ExpectedVersion string  `json:"expected_version"`
}
type DNSOperationResult struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Action  string `json:"action"`
	Status  string `json:"status"`
	Version string `json:"version"`
	Error   string `json:"error"`
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var dnsOwnerLabel = regexp.MustCompile(`^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$`)
var dnsOperationID = regexp.MustCompile(`^dns_[a-f0-9]{24}$`)
var dnsVersion = regexp.MustCompile(`^[a-f0-9]{64}$`)

func ValidDNSZoneName(name string) bool {
	if len(name) > 253 || name != strings.ToLower(name) || strings.HasSuffix(name, ".") {
		return false
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}
func dnsHostname(name string) (string, error) {
	name = strings.TrimSuffix(name, ".")
	_, ipErr := netip.ParseAddr(name)
	if !ValidDNSZoneName(name) || ipErr == nil {
		return "", errors.New("fully qualified DNS hostname required")
	}
	return name + ".", nil
}
func dnsOwner(name, zone string) (string, error) {
	if name == "@" {
		return zone + ".", nil
	}
	full := name
	if !strings.HasSuffix(name, ".") {
		full = name + "." + zone + "."
	}
	if len(full) > 254 || !strings.HasSuffix(full, "."+zone+".") && full != zone+"." {
		return "", errors.New("record owner outside zone")
	}
	for i, label := range strings.Split(strings.TrimSuffix(full, "."), ".") {
		if label == "*" && i == 0 {
			continue
		}
		if !dnsOwnerLabel.MatchString(label) {
			return "", errors.New("invalid record owner")
		}
	}
	return full, nil
}

// Only typed records are accepted. No user-supplied zone text, SOA, include,
// filename, class, escape sequence, or command argument is evaluated.
func NormalizeDNSZone(input DNSZone) (DNSZone, error) {
	z := input
	z.Records = append([]DNSRecord{}, input.Records...)
	if !ValidDNSZoneName(z.Name) || z.Serial == 0 || len(z.Records) == 0 || len(z.Records) > DNSMaxRecords {
		return z, errors.New("invalid zone name, serial or record count")
	}
	var err error
	if z.PrimaryNS, err = dnsHostname(z.PrimaryNS); err != nil {
		return z, err
	}
	if z.Hostmaster, err = dnsHostname(z.Hostmaster); err != nil {
		return z, err
	}
	seen := map[string]bool{}
	ttls := map[string]uint32{}
	types := map[string]map[string]bool{}
	cnames := map[string]string{}
	primary := false
	for i := range z.Records {
		r := &z.Records[i]
		if r.Name, err = dnsOwner(r.Name, z.Name); err != nil {
			return z, err
		}
		if r.TTL > 604800 || len(r.Value) > 1024 || !utf8.ValidString(r.Value) || strings.IndexFunc(r.Value, func(c rune) bool { return unicode.IsControl(c) || unicode.Is(unicode.Cf, c) }) >= 0 {
			return z, errors.New("invalid TTL or record value")
		}
		if r.Type != "MX" && r.Type != "SRV" && r.Priority != nil {
			return z, errors.New("priority is only valid for MX and SRV")
		}
		if r.Type != "SRV" && (r.Weight != nil || r.Port != nil) {
			return z, errors.New("weight and port are only valid for SRV")
		}
		if r.Type != "CAA" && (r.Flags != nil || r.Tag != "") {
			return z, errors.New("flags and tag are only valid for CAA")
		}
		switch r.Type {
		case "A", "AAAA":
			a, e := netip.ParseAddr(r.Value)
			if e != nil || a.Zone() != "" || (r.Type == "A" && !a.Is4()) || (r.Type == "AAAA" && !a.Is6()) {
				return z, errors.New("record requires matching IP address family")
			}
			r.Value = a.String()
		case "CNAME", "MX", "NS":
			if r.Value, err = dnsHostname(r.Value); err != nil {
				return z, err
			}
			if r.Type == "MX" && r.Priority == nil {
				return z, errors.New("MX priority required")
			}
			if r.Type == "CNAME" {
				if r.Name == z.Name+"." || cnames[r.Name] != "" {
					return z, errors.New("one non-apex CNAME per owner")
				}
				cnames[r.Name] = r.Value
			}
			if r.Type == "NS" && r.Name == z.Name+"." && r.Value == z.PrimaryNS {
				primary = true
			}
		case "TXT":
			if r.Value == "" {
				return z, errors.New("empty TXT record")
			}
		case "SRV":
			if r.Priority == nil || r.Weight == nil || r.Port == nil {
				return z, errors.New("SRV priority, weight and port required")
			}
			if r.Value != "." {
				if r.Value, err = dnsHostname(r.Value); err != nil {
					return z, err
				}
			}
		case "CAA":
			if r.Flags == nil || !validCAATag(r.Tag) || r.Value == "" {
				return z, errors.New("CAA flags, alphanumeric tag and nonempty value required")
			}
		default:
			return z, errors.New("supported record types are A, AAAA, CNAME, MX, NS, TXT, SRV and CAA")
		}
		rrset := r.Name + "/" + r.Type
		if ttl, ok := ttls[rrset]; ok && ttl != r.TTL {
			return z, errors.New("RRset TTL must be consistent")
		}
		ttls[rrset] = r.TTL
		if types[r.Name] == nil {
			types[r.Name] = map[string]bool{}
		}
		types[r.Name][r.Type] = true
		b, _ := json.Marshal(r)
		key := string(b)
		if seen[key] {
			return z, errors.New("duplicate record")
		}
		seen[key] = true
	}
	if !primary {
		return z, errors.New("apex NS must include primary_ns")
	}
	for owner, group := range types {
		if group["CNAME"] && len(group) > 1 {
			return z, errors.New("CNAME cannot coexist with other records")
		}
		visited := map[string]bool{}
		for target := owner; cnames[target] != ""; target = cnames[target] {
			if visited[target] {
				return z, errors.New("CNAME cycle")
			}
			visited[target] = true
		}
	}
	for _, r := range z.Records {
		if r.Type == "SRV" && cnames[r.Value] != "" {
			return z, errors.New("SRV target must not be a CNAME")
		}
	}
	sort.Slice(z.Records, func(i, j int) bool {
		a, _ := json.Marshal(z.Records[i])
		b, _ := json.Marshal(z.Records[j])
		return string(a) < string(b)
	})
	if len(RenderDNSZone(z)) > DNSMaxZoneBytes {
		return z, errors.New("zone file exceeds 64 KiB")
	}
	return z, nil
}
func validCAATag(tag string) bool {
	if len(tag) < 1 || len(tag) > 15 {
		return false
	}
	for _, c := range tag {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func DNSZoneVersion(z DNSZone) string {
	raw, _ := json.Marshal(z)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func RenderDNSZone(z DNSZone) []byte {
	var b strings.Builder
	b.WriteString("; hosting-native managed zone v1\n")
	soa := &dns.SOA{Hdr: dns.RR_Header{Name: z.Name + ".", Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: 300}, Ns: z.PrimaryNS, Mbox: z.Hostmaster, Serial: z.Serial, Refresh: 3600, Retry: 600, Expire: 1209600, Minttl: 300}
	b.WriteString(soa.String() + "\n")
	for _, r := range z.Records {
		h := dns.RR_Header{Name: r.Name, Rrtype: dns.StringToType[r.Type], Class: dns.ClassINET, Ttl: r.TTL}
		var rr dns.RR
		switch r.Type {
		case "A":
			a, _ := netip.ParseAddr(r.Value)
			rr = &dns.A{Hdr: h, A: a.AsSlice()}
		case "AAAA":
			a, _ := netip.ParseAddr(r.Value)
			rr = &dns.AAAA{Hdr: h, AAAA: a.AsSlice()}
		case "CNAME":
			rr = &dns.CNAME{Hdr: h, Target: r.Value}
		case "NS":
			rr = &dns.NS{Hdr: h, Ns: r.Value}
		case "MX":
			rr = &dns.MX{Hdr: h, Preference: *r.Priority, Mx: r.Value}
		case "SRV":
			rr = &dns.SRV{Hdr: h, Priority: *r.Priority, Weight: *r.Weight, Port: *r.Port, Target: r.Value}
		case "CAA":
			rr = &dns.CAA{Hdr: h, Flag: *r.Flags, Tag: r.Tag, Value: strings.ReplaceAll(r.Value, `\`, `\\`)}
		case "TXT":
			parts := []string{}
			for raw := []byte(r.Value); len(raw) > 0; {
				n := len(raw)
				if n > 255 {
					n = 255
				}
				// miekg/dns TXT fields use presentation escapes internally.
				// Double literal backslashes so user bytes cannot become escapes.
				parts = append(parts, strings.ReplaceAll(string(raw[:n]), `\`, `\\`))
				raw = raw[n:]
			}
			rr = &dns.TXT{Hdr: h, Txt: parts}
		}
		if rr != nil {
			fmt.Fprintln(&b, rr.String())
		}
	}
	return []byte(b.String())
}
