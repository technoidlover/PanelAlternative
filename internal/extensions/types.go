// Package extensions defines declarative provisioning extensions. It does not
// execute plugin code or accept remote proxy destinations.
package extensions

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Operation struct {
	ID       string `json:"id"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Scope    string `json:"scope"`
	Mutating bool   `json:"mutating"`
}

var Operations = []Operation{
	{"list_accounts", "GET", "/api/v1/hosting-accounts", "hosting.read", false},
	{"list_plans", "GET", "/api/v1/plans", "plans.read", false},
	{"get_account", "GET", "/api/v1/hosting-accounts/{account_id}", "hosting.read", false},
	{"create_account", "POST", "/api/v1/hosting-accounts", "hosting.create", true},
	{"change_plan", "POST", "/api/v1/hosting-accounts/{account_id}/change-plan", "hosting.change_plan", true},
	{"suspend", "POST", "/api/v1/hosting-accounts/{account_id}/suspend", "hosting.suspend", true},
	{"unsuspend", "POST", "/api/v1/hosting-accounts/{account_id}/unsuspend", "hosting.suspend", true},
	{"delete_account", "DELETE", "/api/v1/hosting-accounts/{account_id}", "hosting.delete", true},
	{"create_login_link", "POST", "/api/v1/hosting-accounts/{account_id}/login-links", "hosting.autologin", true},
	{"get_job", "GET", "/api/v1/jobs/{job_id}", "hosting.read", false},
}

type Manifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Operations  []string `json:"operations"`
}
type Plugin struct {
	Manifest  Manifest  `json:"manifest"`
	Enabled   bool      `json:"enabled"`
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

var IDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{2,31}$`)
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

func ValidText(s string, min, max int) bool {
	if len(s) < min || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return false
		}
	}
	return true
}
func Lookup(id string) (Operation, bool) {
	for _, op := range Operations {
		if op.ID == id {
			return op, true
		}
	}
	return Operation{}, false
}
func ValidateManifest(m Manifest) error {
	if !IDPattern.MatchString(m.ID) || !ValidText(m.Name, 1, 100) || strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.Name) != m.Name || !ValidText(m.Description, 0, 512) || !versionPattern.MatchString(m.Version) || len(m.Operations) < 1 || len(m.Operations) > len(Operations) {
		return errors.New("invalid extension manifest")
	}
	seen := map[string]bool{}
	for _, id := range m.Operations {
		if _, ok := Lookup(id); !ok || seen[id] {
			return errors.New("invalid extension operation")
		}
		seen[id] = true
	}
	return nil
}
