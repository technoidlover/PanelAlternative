package control

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/miekg/dns"
)

type DNSLookupResult struct {
	Domain    string           `json:"domain"`
	QueryType string           `json:"query_type"`
	QueriedAt string           `json:"queried_at"`
	Queries   []DNSQueryResult `json:"queries"`
}

type DNSQueryResult struct {
	Type      string      `json:"type"`
	Rcode     string      `json:"rcode"`
	Status    string      `json:"status"`
	Truncated bool        `json:"truncated"`
	Records   []DNSRecord `json:"records"`
}

type DNSRecord struct {
	Name string `json:"name"`
	Type string `json:"type"`
	TTL  uint32 `json:"ttl"`
	Text string `json:"text"`
}

func normalizedDNSLookup(rawDomain, rawType string) (string, string, error) {
	domain := strings.TrimSuffix(rawDomain, ".")
	if len(domain) == 0 || len(domain) > 253 || net.ParseIP(rawDomain) != nil || net.ParseIP(domain) != nil {
		return "", "", errors.New("invalid DNS domain")
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", "", errors.New("DNS domain requires at least two labels")
	}
	ipv4Like := len(labels) == 4
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", "", errors.New("invalid DNS label")
		}
		for i := 0; i < len(label); i++ {
			b := label[i]
			if b < '0' || b > '9' {
				ipv4Like = false
			}
			if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '-') {
				return "", "", errors.New("DNS domain must use ASCII labels")
			}
		}
	}
	if ipv4Like {
		return "", "", errors.New("DNS domain must not resemble an IPv4 address")
	}
	queryType := strings.ToUpper(rawType)
	if queryType == "" {
		queryType = "ALL"
	}
	switch queryType {
	case "ALL", "A", "AAAA", "MX", "CNAME", "NS", "TXT", "SOA", "CAA":
	default:
		return "", "", errors.New("unsupported DNS query type")
	}
	return strings.ToLower(domain), queryType, nil
}

func lookupDNS(ctx context.Context, domain, queryType string) (DNSLookupResult, error) {
	domain, queryType, err := normalizedDNSLookup(domain, queryType)
	if err != nil {
		return DNSLookupResult{}, err
	}
	config, err := dns.ClientConfigFromFile("/etc/resolv.conf")
	if err != nil {
		return DNSLookupResult{}, fmt.Errorf("read DNS resolver configuration: %w", err)
	}
	servers := dnsResolverAddresses(config.Servers)
	return lookupDNSWithServers(ctx, domain, queryType, servers)
}

// Ignore search domains, ports and retry options: only literal resolver IPs
// from the fixed system configuration are used by the production entry point.
func dnsResolverAddresses(configured []string) []string {
	servers := make([]string, 0, 2)
	for _, value := range configured {
		if ip := net.ParseIP(value); ip != nil {
			servers = append(servers, net.JoinHostPort(ip.String(), "53"))
			if len(servers) == 2 {
				break
			}
		}
	}
	return servers
}

// Private injection seam for local fake DNS servers. Caller-supplied resolver
// addresses are never exposed by lookupDNS or its HTTP callers.
func lookupDNSWithServers(ctx context.Context, domain, queryType string, servers []string) (DNSLookupResult, error) {
	domain, queryType, err := normalizedDNSLookup(domain, queryType)
	if err != nil {
		return DNSLookupResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result := DNSLookupResult{Domain: domain, QueryType: queryType, QueriedAt: time.Now().UTC().Format(time.RFC3339), Queries: make([]DNSQueryResult, 0, 3)}
	if len(servers) == 0 {
		return result, errors.New("no IP DNS resolvers configured")
	}
	if len(servers) > 2 {
		servers = servers[:2]
	}
	types := []string{queryType}
	if queryType == "ALL" {
		types = []string{"A", "AAAA", "MX"}
	}
	for _, typ := range types {
		request := new(dns.Msg)
		request.SetQuestion(dns.Fqdn(domain), dns.StringToType[typ])
		var response *dns.Msg
		for _, server := range servers {
			response, err = exchangeDNS(ctx, request, server, "udp")
			if err == nil && response.Truncated {
				response, err = exchangeDNS(ctx, request, server, "tcp")
				if err == nil && response.Truncated {
					err = errors.New("truncated DNS TCP response")
				}
			}
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if !dnsTransportFailure(err) {
				return result, err
			}
		}
		if err != nil {
			return result, fmt.Errorf("DNS %s exchange: %w", typ, err)
		}
		query, err := dnsQueryResult(typ, response)
		if err != nil {
			return result, err
		}
		result.Queries = append(result.Queries, query)
	}
	return result, nil
}

func exchangeDNS(ctx context.Context, request *dns.Msg, server, network string) (*dns.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	client := dns.Client{Net: network, Timeout: 2 * time.Second}
	conn, err := client.DialContext(ctx, server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	// Closing the socket also interrupts reads on explicit cancellation, rather
	// than waiting for the deadline when the caller disconnects.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	// Read full UDP datagrams so a large, valid answer can be cropped explicitly.
	conn.UDPSize = 65535
	if err = conn.WriteMsg(request); err != nil {
		return nil, err
	}
	response, err := conn.ReadMsg()
	if err != nil {
		return nil, err
	}
	if !response.Response || response.Opcode != dns.OpcodeQuery || response.Id != request.Id || len(response.Question) != 1 {
		return nil, errors.New("invalid DNS response envelope or question")
	}
	got, want := response.Question[0], request.Question[0]
	if !strings.EqualFold(got.Name, want.Name) || got.Qtype != want.Qtype || got.Qclass != want.Qclass {
		return nil, errors.New("invalid DNS response envelope or question")
	}
	return response, nil
}

func dnsTransportFailure(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func dnsQueryResult(typ string, response *dns.Msg) (DNSQueryResult, error) {
	query := DNSQueryResult{Type: typ, Rcode: dns.RcodeToString[response.Rcode], Status: "dns_error", Records: make([]DNSRecord, 0)}
	if query.Rcode == "" {
		query.Rcode = fmt.Sprintf("RCODE%d", response.Rcode)
	}
	switch response.Rcode {
	case dns.RcodeNameError:
		query.Status = "nxdomain"
	case dns.RcodeSuccess:
		query.Status = "no_records"
		if len(response.Answer) > 0 {
			query.Status = "answer"
		}
	}
	for i, rr := range response.Answer {
		// Validate even cropped records so an oversized/unsafe record cannot be
		// silently hidden by the output limit.
		if rr == nil || rr.Header() == nil {
			return query, errors.New("invalid DNS answer record")
		}
		header := rr.Header()
		if _, ok := dns.IsDomainName(header.Name); !ok || !dns.IsFqdn(header.Name) {
			return query, errors.New("invalid DNS answer name")
		}
		text := rr.String()
		if len(text) > 4096 || !utf8.ValidString(text) {
			return query, errors.New("DNS record text exceeds limit or is not UTF-8")
		}
		for _, r := range text {
			if unicode.IsControl(r) && r != '\t' {
				return query, errors.New("DNS record text contains control characters")
			}
		}
		if i >= 64 {
			query.Truncated = true
			continue
		}
		rrType := dns.TypeToString[header.Rrtype]
		if rrType == "" {
			rrType = fmt.Sprintf("TYPE%d", header.Rrtype)
		}
		query.Records = append(query.Records, DNSRecord{Name: header.Name, Type: rrType, TTL: header.Ttl, Text: text})
	}
	return query, nil
}
