package node

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"
)

const DefaultDatabaseStateRoot = "/srv/hosting-native/.database-state"

type DatabaseUserSpec struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	State        string `json:"state"`
	Revision     int64  `json:"revision"`
	PasswordHash string `json:"password_hash,omitempty"`
}

type DatabaseSpec struct {
	Users  []DatabaseUserSpec `json:"users,omitempty"`
	ID     string             `json:"id"`
	Engine string             `json:"engine"`
	Name   string             `json:"name"`
	State  string             `json:"state"`
}

type DatabaseEngineInfo struct {
	ID        string `json:"id"`
	Installed bool   `json:"installed"`
}

var databaseLabelPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}$`)
var databaseIDPattern = regexp.MustCompile(`^db_[a-f0-9]{24}$`)

func ValidateDatabaseSpecs(specs []DatabaseSpec) error {
	if len(specs) > 40 {
		return fmt.Errorf("%w: at most 40 database records", ErrInvalidInput)
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, s := range specs {
		if !databaseIDPattern.MatchString(s.ID) || !databaseLabelPattern.MatchString(s.Name) || (s.Engine != "postgresql" && s.Engine != "mariadb") || (s.State != "present" && s.State != "absent") || ids[s.ID] || names[s.Engine+":"+s.Name] {
			return fmt.Errorf("%w: invalid or duplicate database record", ErrInvalidInput)
		}
		ids[s.ID], names[s.Engine+":"+s.Name] = true, true
	}
	return validateDatabaseUsers(specs)
}

func databasePhysicalName(username, name string) string { return "hn_" + username + "_" + name }

// DatabaseEngine accepts only validated identifiers supplied by DatabaseManager.
// EnsureRole verifies the native identity and its existing grants before modifying it.
type DatabaseEngine interface {
	Probe(context.Context) error
	RoleExists(context.Context, string) (bool, error)
	DatabaseExists(context.Context, string) (bool, error)
	EnsureRole(context.Context, string, bool, []string) error
	EnsureDatabase(context.Context, string, string) error
	DropDatabase(context.Context, string, string) error
	DropRole(context.Context, string, []string) error
}

type DatabaseRecord struct {
	DatabaseSpec
	DatabaseName string `json:"database_name"`
	Claimed      bool   `json:"claimed"`
}

type DatabaseManifest struct {
	AccountID   string           `json:"account_id,omitempty"`
	Generation  int64            `json:"generation,omitempty"`
	Desired     []DatabaseSpec   `json:"desired,omitempty"`
	Deleting    bool             `json:"deleting,omitempty"`
	Deleted     bool             `json:"deleted,omitempty"`
	Credentials map[string]bool  `json:"credentials,omitempty"`
	Version     int              `json:"version"`
	Username    string           `json:"username"`
	Roles       map[string]bool  `json:"roles"`
	Databases   []DatabaseRecord `json:"databases"`
}

type DatabaseManifestStore interface {
	Load(string) (*DatabaseManifest, error)
	Save(*DatabaseManifest) error
	Remove(string) error
}

type DatabaseManager struct {
	Store   DatabaseManifestStore
	Engines map[string]DatabaseEngine
}

func NewDatabaseManager(runner CommandRunner) *DatabaseManager {
	if runner == nil {
		runner = newNativeDatabaseRunner()
	}
	return &DatabaseManager{Store: &FileDatabaseManifestStore{Root: DefaultDatabaseStateRoot}, Engines: map[string]DatabaseEngine{
		"postgresql": &NativeDatabaseEngine{Engine: "postgresql", Runner: runner},
		"mariadb":    &NativeDatabaseEngine{Engine: "mariadb", Runner: runner},
	}}
}

func (m *DatabaseManager) Catalog(ctx context.Context) []DatabaseEngineInfo {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out := []DatabaseEngineInfo{}
	for _, name := range []string{"postgresql", "mariadb"} {
		e := m.Engines[name]
		out = append(out, DatabaseEngineInfo{ID: name, Installed: e != nil && e.Probe(ctx) == nil})
	}
	return out
}

func validateDatabaseManifest(manifest *DatabaseManifest, username string) error {
	if manifest.Version != 1 || manifest.Username != username || manifest.Roles == nil {
		return fmt.Errorf("%w: invalid database manifest identity", ErrOwnershipViolation)
	}
	if err := validateCredentialManifest(manifest); err != nil {
		return err
	}
	specs := []DatabaseSpec{}
	for engine, owned := range manifest.Roles {
		if !owned || (engine != "postgresql" && engine != "mariadb") {
			return fmt.Errorf("%w: invalid database role claim", ErrOwnershipViolation)
		}
	}
	for _, record := range manifest.Databases {
		specs = append(specs, record.DatabaseSpec)
		if record.DatabaseName != databasePhysicalName(username, record.Name) || (!record.Claimed && record.State != "absent") || (record.Claimed && !manifest.Roles[record.Engine]) {
			return fmt.Errorf("%w: invalid database resource claim", ErrOwnershipViolation)
		}
	}
	if err := ValidateDatabaseSpecs(specs); err != nil {
		return fmt.Errorf("%w: invalid database manifest records", ErrOwnershipViolation)
	}
	return nil
}

func (m *DatabaseManager) load(username string) (*DatabaseManifest, error) {
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	manifest, err := m.Store.Load(username)
	if err != nil || manifest == nil {
		return manifest, err
	}
	return manifest, validateDatabaseManifest(manifest, username)
}

func (m *DatabaseManager) HasManifest(username string) (bool, error) {
	manifest, err := m.load(username)
	return manifest != nil && !manifest.Deleted, err
}

func databaseOwnedNames(manifest *DatabaseManifest, engine string) []string {
	names := []string{}
	for _, record := range manifest.Databases {
		if record.Engine == engine && record.Claimed {
			names = append(names, record.DatabaseName)
		}
	}
	sort.Strings(names)
	return names
}

// Apply is called only under the reconciler mutation lock after verifying the account marker.
func (m *DatabaseManager) Apply(ctx context.Context, username string, specs []DatabaseSpec, suspended bool) error {
	return m.ApplyIdentity(ctx, username, specs, suspended, "", 0)
}

func (m *DatabaseManager) ApplyIdentity(ctx context.Context, username string, specs []DatabaseSpec, suspended bool, accountID string, generation int64) error {
	if err := m.PrepareIdentity(ctx, username, specs, accountID, generation); err != nil {
		return err
	}
	if err := ValidateDatabaseSpecs(specs); err != nil {
		return err
	}
	manifest, err := m.load(username)
	if err != nil {
		return err
	}
	if manifest == nil {
		if len(specs) == 0 {
			return nil
		}
		manifest = &DatabaseManifest{Version: 1, Username: username, Roles: map[string]bool{}}
	}
	role := LinuxUsername(username)
	for _, spec := range specs {
		found := false
		for i, record := range manifest.Databases {
			if record.ID == spec.ID {
				if record.Engine != spec.Engine || record.Name != spec.Name || (record.State == "absent" && spec.State != "absent") {
					return fmt.Errorf("%w: database identity or tombstone changed", ErrOwnershipViolation)
				}
				manifest.Databases[i].State = spec.State
				manifest.Databases[i].Users = spec.Users
				found = true
				break
			}
			if record.Engine == spec.Engine && record.Name == spec.Name {
				return fmt.Errorf("%w: database name already claimed", ErrOwnershipViolation)
			}
		}
		if found {
			continue
		}
		e := m.Engines[spec.Engine]
		if e == nil {
			return fmt.Errorf("database engine unavailable")
		}
		physical := databasePhysicalName(username, spec.Name)
		exists, err := e.DatabaseExists(ctx, physical)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("%w: unmanaged database collision", ErrOwnershipViolation)
		}
		if spec.State == "present" && !manifest.Roles[spec.Engine] {
			exists, err = e.RoleExists(ctx, role)
			if err != nil {
				return err
			}
			if exists {
				return fmt.Errorf("%w: unmanaged database role collision", ErrOwnershipViolation)
			}
			manifest.Roles[spec.Engine] = true
		}
		manifest.Databases = append(manifest.Databases, DatabaseRecord{DatabaseSpec: spec, DatabaseName: physical, Claimed: spec.State == "present"})
	}
	if err := validateDatabaseManifest(manifest, username); err != nil {
		return err
	}
	if err := m.claimCredentials(ctx, manifest); err != nil {
		return err
	}
	// A synced intent precedes every engine mutation, including tombstone drops.
	if err := m.Store.Save(manifest); err != nil {
		return err
	}
	if err := m.lockCredentials(ctx, manifest); err != nil {
		return err
	}
	applyEngine := func(engine string) error {
		e := m.Engines[engine]
		if e == nil {
			return fmt.Errorf("database engine unavailable")
		}
		if err := e.EnsureRole(ctx, role, suspended, databaseOwnedNames(manifest, engine)); err != nil {
			return err
		}
		for _, record := range manifest.Databases {
			if record.Engine != engine || !record.Claimed {
				continue
			}
			if err := m.applyCredentials(ctx, manifest, record, suspended, true); err != nil {
				return err
			}
			if record.State == "absent" {
				err = e.DropDatabase(ctx, role, record.DatabaseName)
			} else {
				err = e.EnsureDatabase(ctx, role, record.DatabaseName)
			}
			if err != nil {
				return err
			}
			if record.State == "present" {
				if err := m.applyCredentials(ctx, manifest, record, suspended, false); err != nil {
					return err
				}
			}
		}
		return nil
	}
	var failures []error
	for _, engine := range []string{"postgresql", "mariadb"} {
		if !manifest.Roles[engine] {
			continue
		}
		if err := applyEngine(engine); err != nil {
			if !suspended {
				return err
			}
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// RemoveAll requires a verified home marker or external deletion claim at the caller.
// A missing manifest is a no-op and never probes native binaries.
func (m *DatabaseManager) RemoveAll(ctx context.Context, username string) error {
	return m.RemoveAllIdentity(ctx, username, "", 0)
}

func (m *DatabaseManager) RemoveAllIdentity(ctx context.Context, username, accountID string, generation int64) error {
	if err := m.PrepareRemoval(username, accountID, generation); err != nil {
		return err
	}
	manifest, err := m.load(username)
	if err != nil || manifest == nil {
		return err
	}
	if manifest.Deleted {
		return nil
	}
	if err := m.lockCredentials(ctx, manifest); err != nil {
		return err
	}
	for _, record := range manifest.Databases {
		record.State = "absent"
		if err := m.applyCredentials(ctx, manifest, record, true, true); err != nil {
			return err
		}
	}
	role := LinuxUsername(username)
	for _, engine := range []string{"postgresql", "mariadb"} {
		if !manifest.Roles[engine] {
			continue
		}
		e := m.Engines[engine]
		if e == nil {
			return fmt.Errorf("database engine unavailable")
		}
		exists, err := e.RoleExists(ctx, role)
		if err != nil {
			return err
		}
		if exists {
			if err = e.EnsureRole(ctx, role, true, databaseOwnedNames(manifest, engine)); err != nil {
				return err
			}
		}
		for _, record := range manifest.Databases {
			if record.Engine == engine && record.Claimed {
				if err = e.DropDatabase(ctx, role, record.DatabaseName); err != nil {
					return err
				}
			}
		}
		if err = e.DropRole(ctx, role, databaseOwnedNames(manifest, engine)); err != nil {
			return err
		}
	}
	if manifest.AccountID != "" {
		manifest.Deleted = true
		manifest.Databases = nil
		manifest.Roles = map[string]bool{}
		manifest.Credentials = nil
		manifest.Desired = nil
		return m.Store.Save(manifest)
	}
	return m.Store.Remove(username)
}
