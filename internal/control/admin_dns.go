package control

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"hostingnative/internal/node"
)

// AdminDNSSchemaSQL is a migration fragment for the parent's migration registry;
// this module never installs or runs a schema migration itself.
//
//go:embed migrations/0006-dns-fragment.sql
var AdminDNSSchemaSQL string

func init() { knownScopes["dns.read"] = true; knownScopes["dns.manage"] = true }

var adminDNSVersion = regexp.MustCompile(`^[a-f0-9]{64}$`)
var adminDNSOperationID = regexp.MustCompile(`^dns_[a-f0-9]{24}$`)

type adminDNSZone struct {
	Zone           node.DNSZone `json:"zone"`
	Version        string       `json:"version"`
	AppliedVersion string       `json:"applied_version"`
	Status         string       `json:"status"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
}
type adminDNSOperation struct {
	ID        string    `json:"id"`
	ZoneName  string    `json:"zone_name"`
	Action    string    `json:"action"`
	Status    string    `json:"status"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const adminDNSZoneColumns = `zone,version,applied_version,status,created_at,updated_at`
const adminDNSOperationColumns = `id,zone_name,action,status,error,created_at,updated_at`

func scanAdminDNSZone(row scanner) (adminDNSZone, error) {
	var z adminDNSZone
	var raw []byte
	err := row.Scan(&raw, &z.Version, &z.AppliedVersion, &z.Status, &z.CreatedAt, &z.UpdatedAt)
	if err == nil {
		err = json.Unmarshal(raw, &z.Zone)
	}
	return z, err
}
func scanAdminDNSOperation(row scanner) (adminDNSOperation, error) {
	var o adminDNSOperation
	err := row.Scan(&o.ID, &o.ZoneName, &o.Action, &o.Status, &o.Error, &o.CreatedAt, &o.UpdatedAt)
	return o, err
}
func (s *Server) globalDNSAdmin(w http.ResponseWriter, r *http.Request) bool {
	scope := "dns.read"
	if r.Method != "GET" {
		scope = "dns.manage"
	}
	if s.Role != "admin" || current(r).AccountID != "" || !hasScope(current(r).Scopes, scope) {
		problem(w, 403, "forbidden", "global admin DNS credentials required")
		return false
	}
	return true
}

// RegisterAdminDNSRoutes belongs inside the parent's authenticated/CSRF-protected
// admin mux, never on the public mux. Each handler also enforces global scope.
func (s *Server) RegisterAdminDNSRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/dns/zones", s.adminDNSZones)
	mux.HandleFunc("POST /api/v1/admin/dns/zones", s.createAdminDNSZone)
	mux.HandleFunc("GET /api/v1/admin/dns/zones/{name}", s.adminDNSZone)
	mux.HandleFunc("PATCH /api/v1/admin/dns/zones/{name}", s.updateAdminDNSZone)
	mux.HandleFunc("DELETE /api/v1/admin/dns/zones/{name}", s.deleteAdminDNSZone)
	mux.HandleFunc("GET /api/v1/admin/dns/operations", s.adminDNSOperations)
	mux.HandleFunc("GET /api/v1/admin/dns/operations/{id}", s.adminDNSOperation)
	mux.HandleFunc("POST /api/v1/admin/dns/operations/{id}/recover", s.recoverAdminDNSOperation)
}
func (s *Server) adminDNSZones(w http.ResponseWriter, r *http.Request) {
	if !s.globalDNSAdmin(w, r) {
		return
	}
	if len(r.URL.Query()) != 0 {
		problem(w, 400, "invalid_query", "zone list takes no query parameters (maximum 100 managed zones)")
		return
	}
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT `+adminDNSZoneColumns+` FROM admin_dns_zones WHERE status<>'deleted' ORDER BY name LIMIT 101`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	data := []adminDNSZone{}
	for rows.Next() {
		z, e := scanAdminDNSZone(rows)
		if e != nil {
			s.internal(w, e)
			return
		}
		data = append(data, z)
	}
	if rows.Err() != nil {
		s.internal(w, rows.Err())
		return
	}
	writeJSON(w, 200, map[string]any{"data": data, "record_types": []string{"A", "AAAA", "CNAME", "MX", "NS", "TXT", "SRV", "CAA"}, "max_zones": node.DNSMaxZones, "max_records": node.DNSMaxRecords})
}
func (s *Server) adminDNSZone(w http.ResponseWriter, r *http.Request) {
	if !s.globalDNSAdmin(w, r) {
		return
	}
	name := r.PathValue("name")
	if !node.ValidDNSZoneName(name) {
		problem(w, 400, "invalid_zone", "canonical lowercase zone name required")
		return
	}
	z, err := scanAdminDNSZone(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+adminDNSZoneColumns+` FROM admin_dns_zones WHERE name=$1 AND status<>'deleted'`, name))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "managed zone not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, z)
}

type adminDNSInput struct {
	Name            string           `json:"name"`
	PrimaryNS       string           `json:"primary_ns"`
	Hostmaster      string           `json:"hostmaster"`
	Records         []node.DNSRecord `json:"records"`
	ExpectedVersion string           `json:"expected_version"`
	Confirmation    string           `json:"confirmation"`
}

func (s *Server) createAdminDNSZone(w http.ResponseWriter, r *http.Request) {
	s.mutateAdminDNS(w, r, "create")
}
func (s *Server) updateAdminDNSZone(w http.ResponseWriter, r *http.Request) {
	s.mutateAdminDNS(w, r, "update")
}
func (s *Server) deleteAdminDNSZone(w http.ResponseWriter, r *http.Request) {
	s.mutateAdminDNS(w, r, "delete")
}
func (s *Server) mutateAdminDNS(w http.ResponseWriter, r *http.Request, kind string) {
	if !s.globalDNSAdmin(w, r) {
		return
	}
	tx, key, fp := s.dnsMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var in adminDNSInput
	if !decodeAdminDNS(w, r, &in) {
		return
	}
	name := in.Name
	if kind != "create" {
		name = r.PathValue("name")
	}
	if !node.ValidDNSZoneName(name) || kind != "create" && (!adminDNSVersion.MatchString(in.ExpectedVersion) || in.Name != "" && in.Name != name) || kind == "create" && (in.ExpectedVersion != "" || in.Confirmation != "") || kind == "delete" && (in.Confirmation != name || in.PrimaryNS != "" || in.Hostmaster != "" || len(in.Records) != 0) || kind == "update" && in.Confirmation != "" {
		problem(w, 400, "invalid_zone", "canonical zone, expected version and exact delete confirmation required")
		return
	}
	// Global serialization bounds the catalog and coordinates different-zone requests.
	if _, err := tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('admin-dns-catalog',6))`); err != nil {
		s.internal(w, err)
		return
	}
	previous, err := scanAdminDNSZone(tx.QueryRowContext(r.Context(), `SELECT `+adminDNSZoneColumns+` FROM admin_dns_zones WHERE name=$1 FOR UPDATE`, name))
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.internal(w, err)
		return
	}
	if kind == "create" && exists && previous.Status != "deleted" {
		problem(w, 409, "zone_exists", "zone already managed")
		return
	}
	if kind != "create" && (!exists || previous.Status == "deleted") {
		problem(w, 404, "not_found", "managed zone not found")
		return
	}
	if kind != "create" && previous.Version != in.ExpectedVersion {
		problem(w, 409, "version_conflict", "zone changed; reload before editing")
		return
	}
	var busy bool
	if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM admin_dns_operations WHERE status IN ('queued','running','uncertain'))`).Scan(&busy); err != nil {
		s.internal(w, err)
		return
	}
	if busy {
		problem(w, 409, "dns_busy", "a DNS operation is pending or requires recovery")
		return
	}
	serial := uint32(1)
	if exists {
		if previous.Zone.Serial == math.MaxUint32 {
			problem(w, 409, "serial_exhausted", "zone serial exhausted")
			return
		}
		serial = previous.Zone.Serial + 1
	}
	zone := node.DNSZone{Name: name, PrimaryNS: in.PrimaryNS, Hostmaster: in.Hostmaster, Serial: serial, Records: in.Records}
	action := "upsert"
	if kind == "delete" {
		zone = previous.Zone
		action = "delete"
	} else {
		zone, err = node.NormalizeDNSZone(zone)
		if err != nil {
			problem(w, 400, "invalid_records", err.Error())
			return
		}
	}
	if kind == "create" {
		var n int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM admin_dns_zones WHERE status<>'deleted'`).Scan(&n); err != nil {
			s.internal(w, err)
			return
		}
		if n >= node.DNSMaxZones {
			problem(w, 409, "zone_limit", "managed zone limit reached")
			return
		}
	}
	version := node.DNSZoneVersion(zone)
	applied := ""
	if exists {
		applied = previous.AppliedVersion
	}
	raw, _ := json.Marshal(zone)
	if _, err = tx.ExecContext(r.Context(), `INSERT INTO admin_dns_zones(name,zone,version,applied_version,status) VALUES($1,$2,$3,$4,'pending') ON CONFLICT(name) DO UPDATE SET zone=excluded.zone,version=excluded.version,status='pending',updated_at=now()`, name, raw, version, applied); err != nil {
		s.internal(w, err)
		return
	}
	oid := id("dns_")
	payload, _ := json.Marshal(node.DNSApplyRequest{ID: oid, Action: action, Zone: zone, ExpectedVersion: applied})
	if _, err = tx.ExecContext(r.Context(), `INSERT INTO admin_dns_operations(id,actor,zone_name,action,payload,status) VALUES($1,$2,$3,$4,$5,'queued')`, oid, current(r).ID, name, action, payload); err != nil {
		s.internal(w, err)
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "dns.zone."+kind, "", 202, map[string]string{"operation_id": oid, "status": "queued", "zone_name": name, "version": version})
}
func (s *Server) adminDNSOperation(w http.ResponseWriter, r *http.Request) {
	if !s.globalDNSAdmin(w, r) {
		return
	}
	if !adminDNSOperationID.MatchString(r.PathValue("id")) {
		problem(w, 400, "invalid_operation", "invalid DNS operation ID")
		return
	}
	o, err := scanAdminDNSOperation(s.Store.DB.QueryRowContext(r.Context(), `SELECT `+adminDNSOperationColumns+` FROM admin_dns_operations WHERE id=$1`, r.PathValue("id")))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "DNS operation not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, o)
}
func (s *Server) adminDNSOperations(w http.ResponseWriter, r *http.Request) {
	if !s.globalDNSAdmin(w, r) {
		return
	}
	limit := 25
	q := r.URL.Query()
	if len(q) > 1 || len(q["limit"]) > 1 || len(q) == 1 && q.Get("limit") == "" {
		problem(w, 400, "invalid_query", "only limit is supported")
		return
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || strconv.Itoa(n) != v || n < 1 || n > 100 {
			problem(w, 400, "invalid_query", "limit must be 1-100")
			return
		}
		limit = n
	}
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT `+adminDNSOperationColumns+` FROM admin_dns_operations ORDER BY created_at DESC,id DESC LIMIT $1`, limit)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	data := []adminDNSOperation{}
	for rows.Next() {
		o, e := scanAdminDNSOperation(rows)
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
func (s *Server) recoverAdminDNSOperation(w http.ResponseWriter, r *http.Request) {
	if !s.globalDNSAdmin(w, r) {
		return
	}
	oid := r.PathValue("id")
	if !adminDNSOperationID.MatchString(oid) {
		problem(w, 400, "invalid_operation", "invalid DNS operation ID")
		return
	}
	tx, key, fp := s.dnsMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var in struct {
		Confirmation string `json:"confirmation"`
	}
	if !decodeAdminDNS(w, r, &in) {
		return
	}
	if _, err := tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('admin-dns-catalog',6))`); err != nil {
		s.internal(w, err)
		return
	}
	o, err := scanAdminDNSOperation(tx.QueryRowContext(r.Context(), `SELECT `+adminDNSOperationColumns+` FROM admin_dns_operations WHERE id=$1 FOR UPDATE`, oid))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "DNS operation not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	if in.Confirmation != o.ZoneName || o.Status != "uncertain" {
		problem(w, 409, "recovery_conflict", "uncertain operation and exact zone confirmation required")
		return
	}
	if _, err = tx.ExecContext(r.Context(), `UPDATE admin_dns_operations SET status='queued',recover=true,attempts=0,error='',updated_at=now() WHERE id=$1`, oid); err != nil {
		s.internal(w, err)
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "dns.zone.recover", "", 202, map[string]string{"operation_id": oid, "status": "queued", "zone_name": o.ZoneName})
}
