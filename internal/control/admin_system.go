package control

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"hostingnative/internal/systemview"
)

func (s *Server) adminSystem(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.Role != "admin" || current(r).AccountID != "" || !hasScope(current(r).Scopes, "server.read") {
		problem(w, 403, "forbidden", "global server.read required")
		return
	}
	kind := r.PathValue("kind")
	if !systemview.ValidKind(kind) || r.URL.RawQuery != "" {
		problem(w, 400, "invalid_request", "unsupported inspection or query")
		return
	}
	if s.AgentClient == nil {
		problem(w, 503, "unavailable", "native inspection agent unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent/v1/system/"+kind, nil)
	res, e := s.AgentClient.Do(req)
	if e != nil {
		problem(w, 503, "unavailable", "native inspection unavailable")
		return
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1048577))
	if e != nil || len(raw) > 1048576 || res.StatusCode != 200 {
		problem(w, 503, "unavailable", "native inspection unavailable")
		return
	}
	var out systemview.Snapshot
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(new(any)) != io.EOF || systemview.Validate(out, kind) != nil {
		problem(w, 503, "unavailable", "invalid native inspection")
		return
	}
	writeJSON(w, 200, out)
}
