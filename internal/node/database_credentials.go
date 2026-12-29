package node

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var databaseUserIDPattern = regexp.MustCompile(`^dbu_[a-f0-9]{24}$`)
var databaseAccountIDPattern = regexp.MustCompile(`^host_[a-f0-9]{24}$`)
var mariaDatabasePasswordHashPattern = regexp.MustCompile(`^\*[A-F0-9]{40}$`)

func ValidateMariaDatabasePasswordHash(hash string) error {
	if !mariaDatabasePasswordHashPattern.MatchString(hash) || len(hash) != 41 {
		return fmt.Errorf("%w: invalid MariaDB password verifier", ErrInvalidInput)
	}
	return nil
}

func ValidateDatabasePasswordHash(hash string) error {
	parts := strings.Split(hash, "$")
	if len(parts) != 3 || parts[0] != "SCRAM-SHA-256" {
		return fmt.Errorf("%w: invalid database password verifier", ErrInvalidInput)
	}
	salt := strings.Split(parts[1], ":")
	keys := strings.Split(parts[2], ":")
	if len(salt) != 2 || salt[0] != "32768" || len(keys) != 2 {
		return fmt.Errorf("%w: invalid database password verifier", ErrInvalidInput)
	}
	for i, v := range []string{salt[1], keys[0], keys[1]} {
		b, err := base64.StdEncoding.Strict().DecodeString(v)
		size := 32
		if i == 0 {
			size = 16
		}
		if err != nil || len(b) != size || base64.StdEncoding.EncodeToString(b) != v {
			return fmt.Errorf("%w: invalid database password verifier", ErrInvalidInput)
		}
	}
	return nil
}

func validateDatabaseUsers(specs []DatabaseSpec) error {
	ids, names := map[string]bool{}, map[string]bool{}
	total, present := 0, 0
	for _, db := range specs {
		for _, user := range db.Users {
			total++
			if (db.Engine != "postgresql" && db.Engine != "mariadb") || !databaseUserIDPattern.MatchString(user.ID) || !databaseLabelPattern.MatchString(user.Name) || user.Revision < 1 || (user.State != "present" && user.State != "absent") || ids[user.ID] || names[user.Name] {
				return fmt.Errorf("%w: invalid or duplicate database user", ErrInvalidInput)
			}
			ids[user.ID], names[user.Name] = true, true
			if user.State == "present" {
				present++
				if db.State != "present" {
					return fmt.Errorf("%w: present user requires present database", ErrInvalidInput)
				}
				validateHash := ValidateDatabasePasswordHash
				if db.Engine == "mariadb" {
					validateHash = ValidateMariaDatabasePasswordHash
				}
				if err := validateHash(user.PasswordHash); err != nil {
					return err
				}
			} else if user.PasswordHash != "" {
				return fmt.Errorf("%w: absent user must not have verifier", ErrInvalidInput)
			}
		}
	}
	if total > 40 || present > 10 {
		return fmt.Errorf("%w: database user limit exceeded", ErrInvalidInput)
	}
	return nil
}

func databaseCredentialRole(id string) string { return "hnu_" + strings.TrimPrefix(id, "dbu_") }
func hasDatabaseUsers(specs []DatabaseSpec) bool {
	for _, s := range specs {
		if len(s.Users) > 0 {
			return true
		}
	}
	return false
}
func canonicalDatabaseIntent(specs []DatabaseSpec) []DatabaseSpec {
	out := make([]DatabaseSpec, len(specs))
	copy(out, specs)
	for i := range out {
		out[i].Users = append([]DatabaseUserSpec(nil), out[i].Users...)
		sort.Slice(out[i].Users, func(a, b int) bool { return out[i].Users[a].ID < out[i].Users[b].ID })
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}
func sameDatabaseIntent(a, b []DatabaseSpec) bool {
	x, _ := json.Marshal(canonicalDatabaseIntent(a))
	y, _ := json.Marshal(canonicalDatabaseIntent(b))
	return bytes.Equal(x, y)
}

func validateCredentialManifest(m *DatabaseManifest) error {
	if m.AccountID == "" {
		if m.Generation != 0 || m.Deleted || m.Deleting || len(m.Desired) > 0 || len(m.Credentials) > 0 || hasDatabaseUsers(recordsToSpecs(m.Databases)) {
			return fmt.Errorf("%w: missing credential identity", ErrOwnershipViolation)
		}
		return nil
	}
	if !databaseAccountIDPattern.MatchString(m.AccountID) || m.Generation < 1 || ValidateDatabaseSpecs(m.Desired) != nil {
		return fmt.Errorf("%w: invalid credential identity", ErrOwnershipViolation)
	}
	if m.Deleted && (len(m.Databases) > 0 || len(m.Roles) > 0 || len(m.Credentials) > 0 || len(m.Desired) > 0) {
		return fmt.Errorf("%w: invalid deleted credential manifest", ErrOwnershipViolation)
	}
	known := map[string]bool{}
	for _, db := range m.Databases {
		for _, u := range db.Users {
			known[u.ID] = db.Claimed && m.Roles[db.Engine]
		}
	}
	for id, claimed := range m.Credentials {
		if !claimed || !known[id] {
			return fmt.Errorf("%w: invalid credential claim", ErrOwnershipViolation)
		}
	}
	return nil
}
func recordsToSpecs(records []DatabaseRecord) []DatabaseSpec {
	out := make([]DatabaseSpec, 0, len(records))
	for _, r := range records {
		out = append(out, r.DatabaseSpec)
	}
	return out
}

func validateDatabaseHistory(old, next []DatabaseSpec) error {
	dbs := map[string]DatabaseSpec{}
	users := map[string]struct {
		db   string
		user DatabaseUserSpec
	}{}
	names := map[string]string{}
	for _, d := range old {
		dbs[d.ID] = d
		for _, u := range d.Users {
			users[u.ID] = struct {
				db   string
				user DatabaseUserSpec
			}{d.ID, u}
			names[u.Name] = u.ID
		}
	}
	seenDB, seenUsers := map[string]bool{}, map[string]bool{}
	for _, d := range next {
		seenDB[d.ID] = true
		if o, ok := dbs[d.ID]; ok {
			if o.Name != d.Name || o.Engine != d.Engine || (o.State == "absent" && d.State != "absent") {
				return fmt.Errorf("%w: database identity changed", ErrOwnershipViolation)
			}
		}
		for _, o := range old {
			if o.ID != d.ID && o.Engine == d.Engine && o.Name == d.Name {
				return fmt.Errorf("%w: database name reused", ErrOwnershipViolation)
			}
		}
		for _, u := range d.Users {
			seenUsers[u.ID] = true
			if id, ok := names[u.Name]; ok && id != u.ID {
				return fmt.Errorf("%w: database user name reused", ErrOwnershipViolation)
			}
			if o, ok := users[u.ID]; ok {
				if o.db != d.ID || o.user.Name != u.Name || u.Revision < o.user.Revision || (o.user.State == "absent" && u.State != "absent") || (u.Revision == o.user.Revision && u != o.user) {
					return fmt.Errorf("%w: database user history changed", ErrOwnershipViolation)
				}
			}
		}
	}
	for id := range users {
		if !seenUsers[id] {
			return fmt.Errorf("%w: database user history omitted", ErrOwnershipViolation)
		}
	}
	for id, d := range dbs {
		if !seenDB[id] && len(d.Users) > 0 {
			return fmt.Errorf("%w: credential database omitted", ErrOwnershipViolation)
		}
	}
	return nil
}

// PrepareIdentity fences intent before the reconciler changes any managed account resources.
func (m *DatabaseManager) PrepareIdentity(ctx context.Context, username string, specs []DatabaseSpec, accountID string, generation int64) error {
	return m.prepareIdentity(ctx, username, specs, accountID, generation, true)
}

func (m *DatabaseManager) checkIdentity(ctx context.Context, username string, specs []DatabaseSpec, accountID string, generation int64) error {
	return m.prepareIdentity(ctx, username, specs, accountID, generation, false)
}

func (m *DatabaseManager) prepareIdentity(ctx context.Context, username string, specs []DatabaseSpec, accountID string, generation int64, persist bool) error {
	if err := ValidateDatabaseSpecs(specs); err != nil {
		return err
	}
	manifest, err := m.load(username)
	if err != nil {
		return err
	}
	tracked := manifest != nil && manifest.AccountID != ""
	if !tracked && !hasDatabaseUsers(specs) {
		return nil
	}
	if !databaseAccountIDPattern.MatchString(accountID) || generation < 1 {
		return fmt.Errorf("%w: database credentials require account identity", ErrInvalidInput)
	}
	if manifest == nil {
		manifest = &DatabaseManifest{Version: 1, Username: username, Roles: map[string]bool{}}
	}
	if manifest.Deleted || manifest.Deleting || (tracked && (manifest.AccountID != accountID || generation < manifest.Generation)) {
		return fmt.Errorf("%w: stale database identity", ErrOwnershipViolation)
	}
	if tracked && generation == manifest.Generation {
		if !sameDatabaseIntent(manifest.Desired, specs) {
			return fmt.Errorf("%w: conflicting database generation", ErrOwnershipViolation)
		}
		return nil
	}
	if err := validateDatabaseHistory(recordsToSpecs(manifest.Databases), specs); err != nil {
		return err
	}
	history := recordsToSpecs(manifest.Databases)
	if tracked {
		history = manifest.Desired
	}
	if err = validateDatabaseHistory(history, specs); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, db := range manifest.Databases {
		known[db.ID] = true
	}
	for _, db := range specs {
		known[db.ID] = true
	}
	if len(known) > 40 {
		return fmt.Errorf("%w: database history limit exceeded", ErrInvalidInput)
	}
	if !persist {
		return nil
	}
	manifest.AccountID, manifest.Generation, manifest.Desired = accountID, generation, canonicalDatabaseIntent(specs)
	return m.Store.Save(manifest)
}

type DatabaseCredentialEngine interface {
	EnsureCredential(context.Context, string, string, string, string, bool) error
	DropCredential(context.Context, string, string, string) error
}

func (m *DatabaseManager) claimCredentials(ctx context.Context, manifest *DatabaseManifest) error {
	if manifest.Credentials == nil {
		manifest.Credentials = map[string]bool{}
	}
	for _, db := range manifest.Databases {
		for _, u := range db.Users {
			if manifest.Credentials[u.ID] || u.State == "absent" {
				continue
			}
			e := m.Engines[db.Engine]
			if _, ok := e.(DatabaseCredentialEngine); !ok {
				return fmt.Errorf("database credential engine unavailable")
			}
			exists, err := e.RoleExists(ctx, databaseCredentialRole(u.ID))
			if err != nil {
				return err
			}
			if exists {
				return fmt.Errorf("%w: unmanaged database credential collision", ErrOwnershipViolation)
			}
			manifest.Credentials[u.ID] = true
		}
	}
	return nil
}
func (m *DatabaseManager) applyCredentials(ctx context.Context, manifest *DatabaseManifest, db DatabaseRecord, suspended, dropping bool) error {
	for _, u := range db.Users {
		if !manifest.Credentials[u.ID] {
			continue
		}
		e, ok := m.Engines[db.Engine].(DatabaseCredentialEngine)
		if !ok {
			return fmt.Errorf("database credential engine unavailable")
		}
		absent := u.State == "absent" || db.State == "absent"
		if dropping && absent {
			if err := e.DropCredential(ctx, databaseCredentialRole(u.ID), db.DatabaseName, LinuxUsername(manifest.Username)); err != nil {
				return err
			}
		}
		if !dropping && !absent {
			if err := e.EnsureCredential(ctx, databaseCredentialRole(u.ID), db.DatabaseName, LinuxUsername(manifest.Username), u.PasswordHash, suspended); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *DatabaseManager) PrepareRemoval(username, accountID string, generation int64) error {
	manifest, err := m.load(username)
	if err != nil || manifest == nil || manifest.AccountID == "" {
		return err
	}
	if accountID != manifest.AccountID || generation < manifest.Generation || generation < 1 || (generation == manifest.Generation && !manifest.Deleting && !manifest.Deleted) {
		return fmt.Errorf("%w: stale database deletion", ErrOwnershipViolation)
	}
	if !manifest.Deleted {
		manifest.Generation = generation
		manifest.Deleting = true
		return m.Store.Save(manifest)
	}
	return nil
}

type DatabaseCredentialLocker interface {
	LockCredential(context.Context, string, string, string) error
}

func (m *DatabaseManager) lockCredentials(ctx context.Context, manifest *DatabaseManifest) error {
	var failures []error
	for _, db := range manifest.Databases {
		for _, u := range db.Users {
			if !manifest.Credentials[u.ID] {
				continue
			}
			e, ok := m.Engines[db.Engine].(DatabaseCredentialLocker)
			if !ok {
				return fmt.Errorf("database credential lock unavailable")
			}
			if err := e.LockCredential(ctx, databaseCredentialRole(u.ID), db.DatabaseName, LinuxUsername(manifest.Username)); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}
