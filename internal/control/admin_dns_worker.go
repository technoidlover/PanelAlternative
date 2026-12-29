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
	"time"

	"hostingnative/internal/node"
)

// RunDNSOperations must be explicitly started by the parent worker integration.
// It does not use tenant jobs or manufacture an account ownership relationship.
func (w *Worker) RunDNSOperations(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.dnsOperationStep(ctx); err != nil {
				slog.Error("DNS operation", "error", err)
			}
		}
	}
}
func (w *Worker) dnsOperationStep(ctx context.Context) error {
	tx, err := w.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var oid string
	err = tx.QueryRowContext(ctx, `SELECT id FROM admin_dns_operations WHERE status='queued' OR(status='running' AND lease_until<now()) ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&oid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var payload []byte
	var recover bool
	var attempt int
	err = tx.QueryRowContext(ctx, `UPDATE admin_dns_operations SET status='running',attempts=attempts+1,lease_until=now()+interval '90 seconds',updated_at=now() WHERE id=$1 RETURNING payload,recover,attempts`, oid).Scan(&payload, &recover, &attempt)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	var in node.DNSApplyRequest
	if err = json.Unmarshal(payload, &in); err != nil {
		return err
	}
	path := "/v1/dns/operations"
	if recover {
		path = "/v1/dns/recover"
	}
	requestCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, "POST", "http://agent"+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	status, message := "uncertain", "native DNS response unavailable; explicit recovery required"
	if w.Client != nil {
		res, e := w.Client.Do(req)
		if e != nil && attempt < 3 {
			return nil
		}
		if e == nil {
			defer res.Body.Close()
			var out node.DNSOperationResult
			d := json.NewDecoder(io.LimitReader(res.Body, 4096))
			d.DisallowUnknownFields()
			if res.StatusCode == 200 && d.Decode(&out) == nil && d.Decode(new(any)) == io.EOF && out.ID == oid && out.Name == in.Zone.Name && out.Action == in.Action && (out.Status == "failed" || out.Status == "uncertain" || out.Status == "succeeded" && (in.Action == "delete" && out.Version == "" || in.Action == "upsert" && out.Version == node.DNSZoneVersion(in.Zone))) {
				status = out.Status
				message = ""
				if status != "succeeded" {
					message = "native DNS operation " + status + "; inspect native configuration"
				}
			}
		}
	}
	finish, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	tx, err = w.Store.DB.BeginTx(finish, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var actor string
	err = tx.QueryRowContext(finish, `UPDATE admin_dns_operations SET status=$2,error=$3,lease_until=NULL,updated_at=now() WHERE id=$1 AND status='running' AND attempts=$4 RETURNING actor`, oid, status, message, attempt).Scan(&actor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	zoneStatus := status
	applied := ""
	if status == "succeeded" {
		zoneStatus = "ready"
		if in.Action == "delete" {
			zoneStatus = "deleted"
		} else {
			applied = node.DNSZoneVersion(in.Zone)
		}
	}
	if _, err = tx.ExecContext(finish, `UPDATE admin_dns_zones SET status=$2,applied_version=CASE WHEN $3 THEN $4 ELSE applied_version END,updated_at=now() WHERE name=$1`, in.Zone.Name, zoneStatus, status == "succeeded", applied); err != nil {
		return err
	}
	if err = w.Store.audit(finish, tx, actor, "dns.zone."+status, "", oid); err != nil {
		return err
	}
	return tx.Commit()
}
