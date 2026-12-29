package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"hostingnative/internal/node"
)

func init() { knownScopes["ssl.manage"] = true }

// RegisterAdminTLSCSRRoutes belongs on the authenticated admin mux.
func (s *Server) RegisterAdminTLSCSRRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/admin/tls/csr", require("ssl.manage", s.createAdminTLSCSR))
}

func tlsCSRNodeID(actor, key, fingerprint string) string {
	raw, _ := json.Marshal([]string{actor, key, fingerprint})
	return "csr_" + hash(string(raw))[:24]
}

func (s *Server) createAdminTLSCSR(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p := current(r)
	if s.Role != "admin" || p.AccountID != "" || !hasScope(p.Scopes, "ssl.manage") {
		problem(w, 403, "forbidden", "global ssl.manage required")
		return
	}
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed", "POST required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query parameters not accepted")
		return
	}
	if p.Browser && (!sameOrigin(r) || !validCSRF(p.CSRFToken, r.Header.Get("X-CSRF-Token"))) {
		problem(w, 403, "csrf_failed", "same-origin request and CSRF required")
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		media, _, err := mime.ParseMediaType(ct)
		if err != nil || media != "application/json" {
			problem(w, 415, "invalid_content_type", "application/json required")
			return
		}
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	in, e := node.DecodeTLSCSRObject(raw, "hostname", "confirmation")
	if err != nil || e != nil || !node.ValidTLSCSRHostname(in["hostname"]) || in["confirmation"] != in["hostname"] {
		problem(w, 400, "invalid_request", "canonical DNS hostname and exact confirmation required")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	result, err := s.tlsCSRAgent(ctx, node.TLSCSRRequest{ID: tlsCSRNodeID(p.ID, key, fp), Hostname: in["hostname"]})
	if err != nil {
		status := 503
		if errors.Is(err, errAdminTLSCSRConflict) {
			status = 409
		}
		problem(w, status, "csr_unavailable", "CSR unavailable; retry with the same Idempotency-Key")
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "tls.csr.create:"+result.ID+":"+result.Hostname, "", 200, result)
}

var errAdminTLSCSRConflict = errors.New("native CSR journal conflict")

func (s *Server) tlsCSRAgent(ctx context.Context, in node.TLSCSRRequest) (node.TLSCSRResult, error) {
	var out node.TLSCSRResult
	if s.AgentClient == nil {
		return out, errors.New("agent unavailable")
	}
	raw, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, "POST", "http://agent/v1/tls/csr", bytes.NewReader(raw))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := *s.AgentClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req = req.WithContext(ctx)
	res, err := client.Do(req)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	raw, err = io.ReadAll(io.LimitReader(res.Body, 16385))
	if err != nil || len(raw) > 16384 {
		return out, errors.New("invalid native CSR response")
	}
	if res.StatusCode == 409 {
		return out, errAdminTLSCSRConflict
	}
	if res.StatusCode != 200 {
		return out, errors.New("agent CSR unavailable")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF || node.ValidateTLSCSRResult(out, in.ID, in.Hostname) != nil {
		return node.TLSCSRResult{}, errors.New("invalid native CSR response")
	}
	// Returning a typed, verified public-only result prevents key material from
	// entering either the response cache or audit, even on a malformed RPC.
	return out, nil
}
