package control

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
)

const planColumns = `name,version,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes,active`

var planNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func scanPlan(row scanner) (Plan, error) {
	var p Plan
	err := row.Scan(&p.Name, &p.Version, &p.CPUPercent, &p.MemoryBytes, &p.TasksMax, &p.DiskBytes, &p.Inodes, &p.Active)
	return p, err
}

func validatePlan(p Plan) error {
	if !planNamePattern.MatchString(p.Name) {
		return errors.New("name must be 1-64 lowercase letters, digits, underscores or hyphens, starting with a letter")
	}
	if p.CPUPercent < 1 || p.CPUPercent > 1600 {
		return errors.New("cpu_percent must be 1-1600")
	}
	if p.MemoryBytes < 67108864 || p.MemoryBytes > 17179869184 {
		return errors.New("memory_bytes must be 64 MiB-16 GiB")
	}
	if p.TasksMax < 16 || p.TasksMax > 4096 {
		return errors.New("tasks_max must be 16-4096")
	}
	if p.DiskBytes < 8388608 || p.DiskBytes > 8589934592 || p.DiskBytes%1024 != 0 {
		return errors.New("disk_bytes must be 8 MiB-8 GiB in multiples of 1024")
	}
	if p.Inodes < 32 || p.Inodes > 1000000 {
		return errors.New("inodes must be 32-1000000")
	}
	return nil
}

func (s *Server) selectActivePlan(w http.ResponseWriter, r *http.Request, tx *sql.Tx, name string) (int, bool) {
	var version int
	var active bool
	err := tx.QueryRowContext(r.Context(), `SELECT version,active FROM plans WHERE name=$1 FOR SHARE`, name).Scan(&version, &active)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 400, "invalid_plan", "unknown plan")
		return 0, false
	}
	if err != nil {
		s.internal(w, err)
		return 0, false
	}
	if !active {
		problem(w, 409, "inactive_plan", "plan is no longer available for new assignments")
		return 0, false
	}
	return version, true
}

func (s *Server) planVersions(w http.ResponseWriter, r *http.Request) {
	if current(r).AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	name := r.PathValue("name")
	limit, before := 100, 2147483647
	for key, values := range r.URL.Query() {
		if len(values) != 1 || key != "limit" && key != "before_version" {
			problem(w, 400, "invalid_query", "only limit and before_version are accepted once")
			return
		}
		n, err := strconv.Atoi(values[0])
		if err != nil || n < 1 {
			problem(w, 400, "invalid_query", "invalid positive pagination value")
			return
		}
		if key == "limit" {
			if n > 100 {
				problem(w, 400, "invalid_query", "limit must be 1-100")
				return
			}
			limit = n
		} else {
			if n > 2147483647 {
				problem(w, 400, "invalid_query", "invalid before_version")
				return
			}
			before = n
		}
	}
	var active bool
	err := s.Store.DB.QueryRowContext(r.Context(), `SELECT active FROM plans WHERE name=$1`, name).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "not_found", "plan not found")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT name,version,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes,$4::boolean FROM plan_versions WHERE name=$1 AND version<$2 ORDER BY version DESC LIMIT $3`, name, before, limit+1, active)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	list := []Plan{}
	for rows.Next() {
		p, e := scanPlan(rows)
		if e != nil {
			s.internal(w, e)
			return
		}
		list = append(list, p)
	}
	if err = rows.Err(); err != nil {
		s.internal(w, err)
		return
	}
	var next any
	if len(list) > limit {
		list = list[:limit]
		next = strconv.Itoa(list[len(list)-1].Version)
	}
	writeJSON(w, 200, map[string]any{"data": list, "limit": limit, "next_cursor": next})
}

// Plan edits are synchronous catalog transactions; they do not create hosting jobs.
func (s *Server) mutatePlan(w http.ResponseWriter, r *http.Request) {
	p := current(r)
	if p.AccountID != "" {
		problem(w, 403, "forbidden", "global credentials required")
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var err error
	if _, err = tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(20872084)`); err != nil {
		s.internal(w, err)
		return
	}
	var out Plan
	action := "plan.create"
	status := 201
	if r.PathValue("name") == "" {
		var in struct {
			Name        string `json:"name"`
			CPUPercent  int    `json:"cpu_percent"`
			MemoryBytes int64  `json:"memory_bytes"`
			TasksMax    int    `json:"tasks_max"`
			DiskBytes   int64  `json:"disk_bytes"`
			Inodes      int64  `json:"inodes"`
		}
		if !decode(w, r, &in) {
			return
		}
		out = Plan{Name: in.Name, Version: 1, Active: true, CPUPercent: in.CPUPercent, MemoryBytes: in.MemoryBytes, TasksMax: in.TasksMax, DiskBytes: in.DiskBytes, Inodes: in.Inodes}
		if err = validatePlan(out); err != nil {
			problem(w, 400, "invalid_plan", err.Error())
			return
		}
		var count int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM plans`).Scan(&count); err != nil {
			s.internal(w, err)
			return
		}
		if count >= 200 {
			problem(w, 409, "capacity_exhausted", "catalog technical limit of 200 plans reached")
			return
		}
		_, err = tx.ExecContext(r.Context(), `INSERT INTO plans(name,cpu_percent,memory_bytes,tasks_max,disk_bytes,inodes) VALUES($1,$2,$3,$4,$5,$6)`, out.Name, out.CPUPercent, out.MemoryBytes, out.TasksMax, out.DiskBytes, out.Inodes)
	} else {
		out, err = scanPlan(tx.QueryRowContext(r.Context(), `SELECT `+planColumns+` FROM plans WHERE name=$1 FOR UPDATE`, r.PathValue("name")))
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, "not_found", "plan not found")
			return
		}
		if err != nil {
			s.internal(w, err)
			return
		}
		expected := 0
		if r.Method == http.MethodPatch {
			var in struct {
				ExpectedVersion int   `json:"expected_version"`
				Active          *bool `json:"active"`
			}
			if !decode(w, r, &in) {
				return
			}
			if in.Active == nil {
				problem(w, 400, "invalid_plan", "active is required")
				return
			}
			expected = in.ExpectedVersion
			out.Active = *in.Active
			status = 200
			action = "plan.availability"
		} else {
			var in struct {
				ExpectedVersion int   `json:"expected_version"`
				CPUPercent      int   `json:"cpu_percent"`
				MemoryBytes     int64 `json:"memory_bytes"`
				TasksMax        int   `json:"tasks_max"`
				DiskBytes       int64 `json:"disk_bytes"`
				Inodes          int64 `json:"inodes"`
			}
			if !decode(w, r, &in) {
				return
			}
			expected = in.ExpectedVersion
			out.CPUPercent = in.CPUPercent
			out.MemoryBytes = in.MemoryBytes
			out.TasksMax = in.TasksMax
			out.DiskBytes = in.DiskBytes
			out.Inodes = in.Inodes
			if err = validatePlan(out); err != nil {
				problem(w, 400, "invalid_plan", err.Error())
				return
			}
			action = "plan.publish"
		}
		if expected < 1 {
			problem(w, 400, "invalid_plan", "expected_version must be positive")
			return
		}
		if expected != out.Version {
			problem(w, 409, "version_conflict", "catalog version changed; refresh before retrying")
			return
		}
		if action == "plan.publish" {
			if out.Version >= 2147483646 {
				problem(w, 409, "capacity_exhausted", "version limit reached")
				return
			}
			out.Version++
		}
		_, err = tx.ExecContext(r.Context(), `UPDATE plans SET version=$2,cpu_percent=$3,memory_bytes=$4,tasks_max=$5,disk_bytes=$6,inodes=$7,active=$8 WHERE name=$1`, out.Name, out.Version, out.CPUPercent, out.MemoryBytes, out.TasksMax, out.DiskBytes, out.Inodes, out.Active)
	}
	if err != nil {
		s.mutationError(w, err)
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, action+":"+out.Name+":v"+strconv.Itoa(out.Version), "", status, map[string]any{"plan": out})
}
