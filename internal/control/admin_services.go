package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"hostingnative/internal/services"
)

func init() { knownScopes["server.manage"] = true }

type adminServiceOperation struct {
	ID        string    `json:"id"`
	Service   string    `json:"service"`
	Action    string    `json:"action"`
	Status    string    `json:"status"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const serviceOperationColumns = `id,service,action,status,error,created_at,updated_at`

func scanServiceOperation(row scanner) (adminServiceOperation, error) {
	var o adminServiceOperation
	err := row.Scan(&o.ID, &o.Service, &o.Action, &o.Status, &o.Error, &o.CreatedAt, &o.UpdatedAt)
	return o, err
}
func (s *Server) globalServiceAdmin(w http.ResponseWriter, r *http.Request) bool {
	scope := "server.read"
	if r.Method == "POST" {
		scope = "server.manage"
	}
	if s.Role != "admin" || current(r).AccountID != "" || !hasScope(current(r).Scopes, scope) {
		problem(w, 403, "forbidden", "global admin credentials required")
		return false
	}
	return true
}
func (s *Server) adminServices(w http.ResponseWriter, r *http.Request) {
	if !s.globalServiceAdmin(w, r) {
		return
	}
	if s.AgentClient == nil {
		problem(w, 503, "unavailable", "native service agent unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://agent/v1/services", nil)
	res, err := s.AgentClient.Do(req)
	if err != nil {
		problem(w, 503, "unavailable", "native service status unavailable")
		return
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || res.StatusCode != 200 || len(raw) > 65536 || !json.Valid(raw) {
		problem(w, 503, "unavailable", "invalid native service status")
		return
	}
	writeJSON(w, 200, json.RawMessage(raw))
}
func (s *Server) createAdminServiceAction(w http.ResponseWriter, r *http.Request) {
	if !s.globalServiceAdmin(w, r) {
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var in struct {
		Service      string `json:"service"`
		Action       string `json:"action"`
		Confirmation string `json:"confirmation"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !services.AllowedAction(in.Service, in.Action) || in.Confirmation != in.Service {
		problem(w, 400, "invalid_service_action", "managed service, action and exact service confirmation required")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1,1))`, in.Service); err != nil {
		s.internal(w, err)
		return
	}
	var busy bool
	if err := tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM server_operations WHERE service=$1 AND status IN ('queued','running'))`, in.Service).Scan(&busy); err != nil {
		s.internal(w, err)
		return
	}
	if busy {
		problem(w, 409, "service_busy", "another operation is pending for this service")
		return
	}
	oid := id("srv_")
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO server_operations(id,actor,service,action,status) VALUES($1,$2,$3,$4,'queued')`, oid, current(r).ID, in.Service, in.Action); err != nil {
		s.internal(w, err)
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "server.service."+in.Action, "", 202, map[string]string{"operation_id": oid, "status": "queued"})
}
func (s *Server) adminServiceAction(w http.ResponseWriter, r *http.Request) {
	if !s.globalServiceAdmin(w, r) {
		return
	}
	o, err := scanServiceOperation(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+serviceOperationColumns+` FROM server_operations WHERE id=$1`, r.PathValue("id")))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "operation not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, o)
}
func (s *Server) adminServiceActions(w http.ResponseWriter, r *http.Request) {
	if !s.globalServiceAdmin(w, r) {
		return
	}
	limit := 25
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			problem(w, 400, "invalid_query", "limit must be 1-100")
			return
		}
		limit = n
	}
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT `+serviceOperationColumns+` FROM server_operations ORDER BY created_at DESC,id DESC LIMIT $1`, limit)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	data := []adminServiceOperation{}
	for rows.Next() {
		o, e := scanServiceOperation(rows)
		if e != nil {
			s.internal(w, e)
			return
		}
		data = append(data, o)
	}
	if rows.Err() != nil {
		s.internal(w, rows.Err())
		return
	}
	writeJSON(w, 200, map[string]any{"data": data})
}

// RunServiceActions processes durable global operations separately from tenant jobs.
// An expired lease replays the SAME native operation ID; the agent journal prevents double execution.
func (w *Worker) RunServiceActions(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.serviceActionStep(ctx); err != nil {
				slog.Error("native service operation", "error", err)
			}
		}
	}
}
func (w *Worker) serviceActionStep(ctx context.Context) error {
	tx, err := w.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var oid string
	err = tx.QueryRowContext(ctx, `SELECT id FROM server_operations WHERE status='queued' OR (status='running' AND lease_until<now()) ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&oid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var attempt int64
	if err = tx.QueryRowContext(ctx, `UPDATE server_operations SET attempts=attempts+1 WHERE id=$1 RETURNING attempts`, oid).Scan(&attempt); err != nil {
		return err
	}
	o, err := scanServiceOperation(tx.QueryRowContext(ctx, `UPDATE server_operations SET status='running',lease_until=now()+interval '60 seconds',updated_at=now() WHERE id=$1 RETURNING `+serviceOperationColumns, oid))
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]string{"id": o.ID, "service": o.Service, "action": o.Action})
	requestCtx, requestCancel := context.WithTimeout(ctx, 30*time.Second)
	defer requestCancel()
	req, err := http.NewRequestWithContext(requestCtx, "POST", "http://agent/v1/service-actions", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	status, message := "uncertain", "native response unavailable; inspect service state before a new operation"
	res, e := w.Client.Do(req)
	// Reclaiming the same ID is safe because the privileged agent persists it.
	// Leave the fenced lease intact for transient failures, with bounded retries.
	if (e != nil || (res != nil && res.StatusCode == 503)) && attempt < 3 {
		if res != nil {
			res.Body.Close()
		}
		return nil
	}
	if e == nil {
		defer res.Body.Close()
		var reply struct {
			ID      string `json:"id"`
			Service string `json:"service"`
			Action  string `json:"action"`
			Status  string `json:"status"`
			Error   string `json:"error"`
		}
		d := json.NewDecoder(io.LimitReader(res.Body, 4096))
		if res.StatusCode == 200 && d.Decode(&reply) == nil && d.Decode(new(any)) == io.EOF && reply.ID == o.ID && reply.Service == o.Service && reply.Action == o.Action && (reply.Status == "succeeded" || reply.Status == "failed" || reply.Status == "uncertain") {
			status = reply.Status
			message = ""
			if status != "succeeded" {
				message = "native service operation " + status + "; inspect the system journal"
			}
		}
	}
	// Persist outcome even when the process context was canceled after native execution.
	finish, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = w.Store.DB.ExecContext(finish, `UPDATE server_operations SET status=$2,error=$3,lease_until=NULL,updated_at=now() WHERE id=$1 AND status='running' AND attempts=$4`, o.ID, status, message, attempt)
	return err
}
