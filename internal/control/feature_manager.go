package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

func init() { knownScopes["features.manage"] = true }

const maxFeatureRevision int64 = 9007199254740991

var featureVersionPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var featureIDPattern = regexp.MustCompile(`^fl_[a-f0-9]{24}$`)

type managedFeatureList struct {
	ID                   string       `json:"id"`
	Name                 string       `json:"name"`
	Features             featureFlags `json:"features"`
	Version              string       `json:"version"`
	revision             int64
	createdAt, updatedAt time.Time
}

const featureListColumns = `id,name,features,revision,created_at,updated_at`

func validFeatureFlags(flags featureFlags) bool {
	if len(flags) != len(nativeFeatureDefinitions) {
		return false
	}
	for _, d := range nativeFeatureDefinitions {
		if _, ok := flags[d.Key]; !ok {
			return false
		}
	}
	return true
}
func validFeatureName(name string) bool {
	return utf8.ValidString(name) && len(name) > 0 && len(name) <= 100 && strings.TrimSpace(name) == name && strings.IndexFunc(name, unicode.IsControl) < 0
}
func featureListVersion(list managedFeatureList) string {
	b, _ := json.Marshal(struct {
		ID, Name string
		Features featureFlags
		Revision int64
	}{list.ID, list.Name, list.Features, list.revision})
	return hash(string(b))
}
func scanFeatureList(row scanner) (managedFeatureList, error) {
	var out managedFeatureList
	var raw []byte
	err := row.Scan(&out.ID, &out.Name, &raw, &out.revision, &out.createdAt, &out.updatedAt)
	if err == nil {
		err = json.Unmarshal(raw, &out.Features)
	}
	if err == nil && (!validFeatureFlags(out.Features) || !validFeatureName(out.Name)) {
		err = errors.New("invalid stored feature list")
	}
	if err == nil {
		out.Version = featureListVersion(out)
	}
	return out, err
}
func (s *Server) featureManagerAllowed(w http.ResponseWriter, r *http.Request, binding bool) bool {
	p := current(r)
	if s.Role != "admin" || p.AccountID != "" || !hasScope(p.Scopes, "features.manage") || (binding && !hasScope(p.Scopes, "plans.manage")) {
		problem(w, 403, "forbidden", "global features.manage required; binding writes also require plans.manage")
		return false
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		problem(w, 400, "invalid_query", "query parameters are not accepted")
		return false
	}
	return true
}
func (s *Server) featureLists(w http.ResponseWriter, r *http.Request) {
	if !s.featureManagerAllowed(w, r, false) {
		return
	}
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT `+featureListColumns+` FROM feature_lists ORDER BY name,id LIMIT 201`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []managedFeatureList{}
	for rows.Next() {
		list, e := scanFeatureList(rows)
		if e != nil {
			s.internal(w, e)
			return
		}
		out = append(out, list)
	}
	if err = rows.Err(); err != nil {
		s.internal(w, err)
		return
	}
	if len(out) > 200 {
		s.internal(w, errors.New("feature list capacity exceeded"))
		return
	}
	writeJSON(w, 200, map[string]any{"data": out, "definitions": nativeFeatureDefinitions})
}

// Decode exact, case-sensitive keys once. Preserve original request bytes for
// syncMutationTx's idempotency fingerprint; nested feature duplicates also fail.
func decodeFeatureObject(raw []byte, fields []string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return nil, errors.New("object required")
	}
	allowed := map[string]bool{}
	for _, f := range fields {
		allowed[f] = true
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		token, e := d.Token()
		name, ok := token.(string)
		if e != nil || !ok || !allowed[name] || out[name] != nil {
			return nil, errors.New("unknown or duplicate field")
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, errors.New("invalid value")
		}
		out[name] = value
	}
	token, err = d.Token()
	if err != nil || token != json.Delim('}') || len(out) != len(fields) || d.Decode(new(any)) != io.EOF {
		return nil, errors.New("all fields required exactly once")
	}
	return out, nil
}
func readFeatureObject(w http.ResponseWriter, r *http.Request, fields []string) (map[string]json.RawMessage, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		problem(w, 400, "invalid_json", "invalid JSON body")
		return nil, false
	}
	value, err := decodeFeatureObject(raw, fields)
	if err != nil {
		problem(w, 400, "invalid_json", err.Error())
		return nil, false
	}
	return value, true
}
func parseFeatureFlags(raw []byte) (featureFlags, error) {
	fields := []string{}
	for _, d := range nativeFeatureDefinitions {
		fields = append(fields, d.Key)
	}
	values, err := decodeFeatureObject(raw, fields)
	if err != nil {
		return nil, err
	}
	flags := featureFlags{}
	for key, value := range values {
		if string(value) != "true" && string(value) != "false" {
			return nil, errors.New("feature values must be booleans")
		}
		flags[key] = string(value) == "true"
	}
	return flags, nil
}
func featureMutationLock(tx *sql.Tx, r *http.Request) error {
	_, err := tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('feature-manager/catalog',0))`)
	return err
}
func (s *Server) featureMutationError(w http.ResponseWriter, err error) {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		if pg.Code == "23505" {
			problem(w, 409, "name_conflict", "feature list name already exists")
			return
		}
		if pg.Code == "23503" {
			problem(w, 409, "feature_list_in_use", "feature list is assigned or referenced resource changed")
			return
		}
	}
	s.internal(w, err)
}
func (s *Server) mutateFeatureList(w http.ResponseWriter, r *http.Request) {
	if !s.featureManagerAllowed(w, r, false) {
		return
	}
	if r.Method != "POST" && r.Method != "PATCH" && r.Method != "DELETE" {
		problem(w, 405, "method_not_allowed", "POST, PATCH or DELETE required")
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fields := []string{"name", "features"}
	if r.Method == "PATCH" {
		fields = append(fields, "expected_version")
	}
	if r.Method == "DELETE" {
		fields = []string{"expected_version", "confirmation"}
	}
	in, ok := readFeatureObject(w, r, fields)
	if !ok {
		return
	}
	var name, expected, confirmation string
	var flags featureFlags
	var err error
	if r.Method != "DELETE" {
		if json.Unmarshal(in["name"], &name) != nil || !validFeatureName(name) {
			problem(w, 400, "invalid_feature_list", "name must be 1-100 UTF-8 bytes without controls or edge whitespace")
			return
		}
		flags, err = parseFeatureFlags(in["features"])
		if err != nil {
			problem(w, 400, "invalid_feature_list", "exactly six known boolean features required")
			return
		}
	}
	if r.Method != "POST" {
		if json.Unmarshal(in["expected_version"], &expected) != nil || !featureVersionPattern.MatchString(expected) {
			problem(w, 400, "invalid_feature_list", "expected_version must be SHA256 hex")
			return
		}
		if !featureIDPattern.MatchString(r.PathValue("id")) {
			problem(w, 404, "not_found", "feature list not found")
			return
		}
	}
	if r.Method == "DELETE" && json.Unmarshal(in["confirmation"], &confirmation) != nil {
		problem(w, 400, "invalid_feature_list", "exact confirmation required")
		return
	}
	if err = featureMutationLock(tx, r); err != nil {
		s.internal(w, err)
		return
	}
	var list managedFeatureList
	if r.Method == "POST" {
		var count int
		if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM feature_lists`).Scan(&count); err != nil {
			s.internal(w, err)
			return
		}
		if count >= 200 {
			problem(w, 409, "capacity_exhausted", "maximum 200 feature lists")
			return
		}
		raw, _ := json.Marshal(flags)
		list, err = scanFeatureList(tx.QueryRowContext(r.Context(), `INSERT INTO feature_lists(id,name,features) VALUES($1,$2,$3) RETURNING `+featureListColumns, id("fl_"), name, raw))
	} else {
		list, err = scanFeatureList(tx.QueryRowContext(r.Context(), `SELECT `+featureListColumns+` FROM feature_lists WHERE id=$1 FOR UPDATE`, r.PathValue("id")))
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, "not_found", "feature list not found")
			return
		}
		if err != nil {
			s.internal(w, err)
			return
		}
		if list.Version != expected {
			problem(w, 409, "revision_conflict", "feature list changed; refresh before editing")
			return
		}
		if r.Method == "DELETE" {
			if confirmation != list.Name {
				problem(w, 400, "invalid_confirmation", "exact feature list name required")
				return
			}
			var assigned bool
			if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM plan_feature_lists WHERE feature_list_id=$1)`, list.ID).Scan(&assigned); err != nil {
				s.internal(w, err)
				return
			}
			if assigned {
				problem(w, 409, "feature_list_in_use", "unassign all packages before deleting this list")
				return
			}
			if _, err = tx.ExecContext(r.Context(), `DELETE FROM feature_lists WHERE id=$1`, list.ID); err != nil {
				s.featureMutationError(w, err)
				return
			}
			s.finishSyncMutation(w, r, tx, key, fp, "feature_list.delete:"+list.ID, "", 200, map[string]any{"id": list.ID, "deleted": true})
			return
		}
		if list.revision >= maxFeatureRevision {
			problem(w, 409, "capacity_exhausted", "feature list revision exhausted")
			return
		}
		raw, _ := json.Marshal(flags)
		list, err = scanFeatureList(tx.QueryRowContext(r.Context(), `UPDATE feature_lists SET name=$2,features=$3,revision=revision+1,updated_at=now() WHERE id=$1 RETURNING `+featureListColumns, list.ID, name, raw))
	}
	if err != nil {
		s.featureMutationError(w, err)
		return
	}
	status := 200
	operation := "feature_list.update:"
	if r.Method == "POST" {
		status = 201
		operation = "feature_list.create:"
	}
	s.finishSyncMutation(w, r, tx, key, fp, operation+list.ID, "", status, map[string]any{"feature_list": list})
}

type managedFeatureBinding struct {
	PlanID        string  `json:"plan_id"`
	PlanVersion   int     `json:"plan_version"`
	PlanName      string  `json:"plan_name"`
	FeatureListID *string `json:"feature_list_id"`
}
type featureBindingsResponse struct {
	Revision string                  `json:"revision"`
	Data     []managedFeatureBinding `json:"data"`
}
type featureBindingsReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readFeatureBindings(ctx context.Context, reader featureBindingsReader) (featureBindingsResponse, error) {
	out := featureBindingsResponse{Data: []managedFeatureBinding{}}
	rows, err := reader.QueryContext(ctx, `SELECT p.name,p.version,b.feature_list_id,COALESCE(b.revision,0) FROM plans p LEFT JOIN plan_feature_lists b ON b.plan_name=p.name ORDER BY p.name LIMIT 201`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	revisions := []int64{}
	for rows.Next() {
		var binding managedFeatureBinding
		var revision int64
		if err = rows.Scan(&binding.PlanName, &binding.PlanVersion, &binding.FeatureListID, &revision); err != nil {
			return out, err
		}
		binding.PlanID = binding.PlanName
		out.Data = append(out.Data, binding)
		revisions = append(revisions, revision)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if len(out.Data) > 200 {
		return out, errors.New("plan catalog capacity exceeded")
	}
	raw, _ := json.Marshal(struct {
		Data      []managedFeatureBinding
		Revisions []int64
	}{out.Data, revisions})
	out.Revision = hash(string(raw))
	return out, nil
}
func (s *Server) featureListBindings(w http.ResponseWriter, r *http.Request) {
	if !s.featureManagerAllowed(w, r, false) {
		return
	}
	out, err := readFeatureBindings(r.Context(), s.Store.DB)
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, out)
}
func (s *Server) mutateFeatureListBinding(w http.ResponseWriter, r *http.Request) {
	if !s.featureManagerAllowed(w, r, true) {
		return
	}
	tx, key, fp := s.syncMutationTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	in, ok := readFeatureObject(w, r, []string{"plan_id", "plan_version", "feature_list_id", "expected_revision"})
	if !ok {
		return
	}
	var planID, expected string
	var version int
	var listID *string
	if json.Unmarshal(in["plan_id"], &planID) != nil || !planNamePattern.MatchString(planID) || json.Unmarshal(in["plan_version"], &version) != nil || version < 1 ||
		json.Unmarshal(in["expected_revision"], &expected) != nil || !featureVersionPattern.MatchString(expected) || json.Unmarshal(in["feature_list_id"], &listID) != nil || (listID != nil && !featureIDPattern.MatchString(*listID)) {
		problem(w, 400, "invalid_binding", "valid plan id/version, nullable list id and expected_revision are required")
		return
	}
	// Same lock order for every binding writer; serialize current-plan versions
	// with catalog mutations, then feature edits/deletes and assignments.
	if _, err := tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(20872084)`); err != nil {
		s.internal(w, err)
		return
	}
	if err := featureMutationLock(tx, r); err != nil {
		s.internal(w, err)
		return
	}
	snapshot, err := readFeatureBindings(r.Context(), tx)
	if err != nil {
		s.internal(w, err)
		return
	}
	if snapshot.Revision != expected {
		problem(w, 409, "revision_conflict", "feature bindings or package catalog changed; refresh before assigning")
		return
	}
	var selected *managedFeatureBinding
	for i := range snapshot.Data {
		if snapshot.Data[i].PlanID == planID {
			selected = &snapshot.Data[i]
			break
		}
	}
	if selected == nil {
		problem(w, 404, "not_found", "package not found")
		return
	}
	if selected.PlanVersion != version {
		problem(w, 409, "revision_conflict", "package version changed")
		return
	}
	if listID != nil {
		var exists bool
		if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM feature_lists WHERE id=$1)`, *listID).Scan(&exists); err != nil {
			s.internal(w, err)
			return
		}
		if !exists {
			problem(w, 404, "not_found", "feature list not found")
			return
		}
	}
	var revision int64
	err = tx.QueryRowContext(r.Context(), `INSERT INTO plan_feature_lists(plan_name,feature_list_id) VALUES($1,$2) ON CONFLICT(plan_name) DO UPDATE SET feature_list_id=excluded.feature_list_id,revision=plan_feature_lists.revision+1 WHERE plan_feature_lists.revision<$3 RETURNING revision`, planID, listID, maxFeatureRevision).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 409, "capacity_exhausted", "binding revision exhausted")
		return
	}
	if err != nil {
		s.featureMutationError(w, err)
		return
	}
	selected.FeatureListID = listID
	updated, err := readFeatureBindings(r.Context(), tx)
	if err != nil {
		s.internal(w, err)
		return
	}
	s.finishSyncMutation(w, r, tx, key, fp, "feature_list.bind:"+planID, "", 200, map[string]any{"binding": selected, "revision": updated.Revision})
}
