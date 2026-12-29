package control

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"
)

var dnsLookupSlots = make(chan struct{}, 4)

func (s *Server) dnsLookup(w http.ResponseWriter, r *http.Request) {
	aid := r.PathValue("id")
	if !canAccount(current(r), aid) {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	account, err := s.Store.account(r.Context(), aid)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (account.Lifecycle == "deleted" || account.Lifecycle == "deleting") {
		problem(w, 404, "not_found", "hosting not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(r.URL.RawQuery) > 1024 || len(query["domain"]) != 1 || len(query["type"]) > 1 || r.ContentLength != 0 {
		problem(w, 400, "invalid_request", "provide one domain and optional DNS record type")
		return
	}
	for key := range query {
		if key != "domain" && key != "type" {
			problem(w, 400, "invalid_request", "unsupported DNS lookup parameter")
			return
		}
	}
	domain, queryType, err := normalizedDNSLookup(query.Get("domain"), query.Get("type"))
	if err != nil {
		problem(w, 400, "invalid_request", "invalid domain or DNS record type")
		return
	}
	select {
	case dnsLookupSlots <- struct{}{}:
		defer func() { <-dnsLookupSlots }()
	default:
		problem(w, 429, "busy", "DNS lookup busy; retry later")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	lookup := s.DNSLookup
	if lookup == nil {
		lookup = lookupDNS
	}
	result, err := lookup(ctx, domain, queryType)
	if err != nil {
		var timeout net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
			problem(w, 504, "dns_timeout", "DNS lookup timed out; retry later")
		} else if errors.Is(err, context.Canceled) {
			problem(w, 408, "request_cancelled", "DNS lookup cancelled")
		} else {
			problem(w, 502, "dns_unavailable", "DNS resolver could not complete this lookup")
		}
		return
	}
	writeJSON(w, 200, result)
}
