package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
)

type featureFlags map[string]bool
type featureDefinition struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

var nativeFeatureDefinitions = []featureDefinition{
	{"file_manager", "Trình quản lý tệp"}, {"databases", "Cơ sở dữ liệu"}, {"database_backups", "Sao lưu cơ sở dữ liệu"},
	{"domains", "Tên miền"}, {"mail", "Email"}, {"sftp", "SFTP"},
}
var nativeFeatureScopes = map[string][]string{
	"file_manager":     {"hosting.files.read", "hosting.files.write"},
	"databases":        {"hosting.databases", "hosting.database_users"},
	"database_backups": {"hosting.database_backups"}, "domains": {"hosting.domains"},
	"mail": {"hosting.mail_domains", "hosting.mailboxes"}, "sftp": {"hosting.sftp"},
}

func allNativeFeatures() featureFlags {
	out := featureFlags{}
	for _, d := range nativeFeatureDefinitions {
		out[d.Key] = true
	}
	return out
}

// Only these six native features may be disabled. Runtime/read/login/password
// capabilities are deliberately absent, and this policy never changes SSH access.
func filteredFeatureScopes(scopes []string, flags featureFlags) []string {
	denied := map[string]bool{}
	for feature, group := range nativeFeatureScopes {
		if !flags[feature] {
			for _, scope := range group {
				denied[scope] = true
			}
		}
	}
	if len(denied) == 0 {
		return append([]string{}, scopes...)
	}
	out := []string{}
	for _, scope := range scopes {
		if scope == "*" {
			// A tenant wildcard must not bypass feature policy through hasScope.
			for known := range knownScopes {
				if known != "*" && !denied[known] {
					out = append(out, known)
				}
			}
			sort.Strings(out)
			return out
		}
		if !denied[scope] {
			out = append(out, scope)
		}
	}
	return out
}

type featurePolicyReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func featurePolicyForAccount(ctx context.Context, reader featurePolicyReader, accountID string) (featureFlags, error) {
	var raw []byte
	err := reader.QueryRowContext(ctx, `SELECT f.features FROM accounts a LEFT JOIN plan_feature_lists b ON b.plan_name=a.plan_name LEFT JOIN feature_lists f ON f.id=b.feature_list_id WHERE a.id=$1`, accountID).Scan(&raw)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return allNativeFeatures(), nil
	}
	var flags featureFlags
	if json.Unmarshal(raw, &flags) != nil || !validFeatureFlags(flags) {
		return nil, errors.New("invalid stored feature policy")
	}
	return flags, nil
}
func (s *Server) applyFeaturePolicy(ctx context.Context, p *principal) error {
	if p.AccountID == "" {
		return nil
	}
	if p.Features == nil {
		flags, err := featurePolicyForAccount(ctx, s.Store.DB, p.AccountID)
		if err != nil {
			return err
		}
		p.Features = flags
	}
	p.Scopes = filteredFeatureScopes(p.Scopes, p.Features)
	return nil
}

// Match resource segments, never arbitrary user path prefixes. Go's mux performs
// its normal ownership and method checks afterwards. Runtime/jobs/account reads
// remain available even when every managed feature is disabled.
func featureForResource(path string) (accountID, feature string) {
	if path == "/api/v1/database-engines" {
		return "", "databases"
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 5 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "hosting-accounts" || parts[3] == "" {
		return "", ""
	}
	accountID = parts[3]
	switch parts[4] {
	case "files":
		feature = "file_manager"
	case "databases", "database-users":
		feature = "databases"
	case "database-backups":
		feature = "database_backups"
	case "domains":
		feature = "domains"
	case "dns":
		if len(parts) == 6 && parts[5] == "lookup" {
			feature = "domains"
		}
	case "mail-domains", "mailboxes":
		feature = "mail"
	case "sftp":
		feature = "sftp"
	}
	return accountID, feature
}
func featureResourceAllowed(p principal, path string) bool {
	if p.AccountID == "" || p.Features == nil {
		return true
	}
	accountID, feature := featureForResource(path)
	return feature == "" || (accountID != "" && accountID != p.AccountID) || p.Features[feature]
}
func (s *Server) featurePolicyRequest(w http.ResponseWriter, r *http.Request, p *principal) bool {
	if err := s.applyFeaturePolicy(r.Context(), p); err != nil {
		s.internal(w, err)
		return false
	}
	if !featureResourceAllowed(*p, r.URL.Path) {
		problem(w, 403, "feature_disabled", "feature disabled by account plan policy")
		return false
	}
	return true
}
