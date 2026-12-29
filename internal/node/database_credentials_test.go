package node

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func credentialTestHash() string {
	return "SCRAM-SHA-256$32768:" + base64.StdEncoding.EncodeToString(make([]byte, 16)) + "$" + base64.StdEncoding.EncodeToString(make([]byte, 32)) + ":" + base64.StdEncoding.EncodeToString(make([]byte, 32))
}
func credentialTestSpec() DatabaseSpec {
	d := databaseTestSpec("postgresql", "app")
	d.Users = []DatabaseUserSpec{{ID: "dbu_" + strings.Repeat("b", 24), Name: "writer", State: "present", Revision: 1, PasswordHash: credentialTestHash()}}
	return d
}

const credentialTestAccount = "host_aaaaaaaaaaaaaaaaaaaaaaaa"

type credentialFakeEngine struct {
	*fakeDatabaseEngine
	store *memoryDatabaseStore
	fail  bool
	seen  string
}

func (e *credentialFakeEngine) EnsureCredential(_ context.Context, role, db, tenant, hash string, suspended bool) error {
	m, _ := e.store.Load("alpha")
	if m == nil || !m.Credentials["dbu_"+strings.TrimPrefix(role, "hnu_")] {
		panic("mutation without durable claim")
	}
	e.roles[role] = true
	e.locked[role] = true
	e.seen = hash
	if e.fail {
		e.fail = false
		return errors.New("interrupted credential")
	}
	e.locked[role] = suspended
	return nil
}
func (e *credentialFakeEngine) DropCredential(_ context.Context, role, db, tenant string) error {
	e.mutate("drop-credential:" + role)
	delete(e.roles, role)
	return nil
}
func credentialTestManager() (*DatabaseManager, *memoryDatabaseStore, *credentialFakeEngine) {
	m, s, p, _ := databaseTestManager()
	e := &credentialFakeEngine{fakeDatabaseEngine: p, store: s}
	m.Engines["postgresql"] = e
	return m, s, e
}
func TestCredentialStrictVerifierAndGlobalLimits(t *testing.T) {
	good := credentialTestHash()
	for _, h := range []string{"", strings.Replace(good, "32768", "4096", 1), good + "\n", strings.Replace(good, "SCRAM-SHA-256", "md5", 1), strings.Replace(good, ":", ":'", 1)} {
		if ValidateDatabasePasswordHash(h) == nil {
			t.Fatal("accepted malformed verifier")
		}
	}
	d := credentialTestSpec()
	if ValidateDatabaseSpecs([]DatabaseSpec{d}) != nil {
		t.Fatal("valid verifier rejected")
	}
	for i := 1; i <= 10; i++ {
		u := d.Users[0]
		u.ID = fmt.Sprintf("dbu_%024x", i)
		u.Name = fmt.Sprintf("user%d", i)
		d.Users = append(d.Users, u)
	}
	if ValidateDatabaseSpecs([]DatabaseSpec{d}) == nil {
		t.Fatal("accepted 11 active users")
	}
	for i := range d.Users {
		d.Users[i].State = "absent"
		d.Users[i].PasswordHash = ""
	}
	for i := 11; i < 41; i++ {
		d.Users = append(d.Users, DatabaseUserSpec{ID: fmt.Sprintf("dbu_%024x", i), Name: fmt.Sprintf("user%d", i), State: "absent", Revision: 1})
	}
	if ValidateDatabaseSpecs([]DatabaseSpec{d}) == nil {
		t.Fatal("accepted 41 history entries")
	}
}
func TestCredentialIntentFenceBeforeMutationAndCrashRetry(t *testing.T) {
	ctx := context.Background()
	m, s, e := credentialTestManager()
	d := credentialTestSpec()
	specs := []DatabaseSpec{d}
	if err := m.Apply(ctx, "alpha", specs, false); err == nil {
		t.Fatal("legacy credentials accepted")
	}
	e.fail = true
	if err := m.ApplyIdentity(ctx, "alpha", specs, false, credentialTestAccount, 2); err == nil {
		t.Fatal("missing interruption")
	}
	role := databaseCredentialRole(d.Users[0].ID)
	if !e.locked[role] {
		t.Fatal("interrupted user unlocked")
	}
	if err := m.ApplyIdentity(ctx, "alpha", specs, false, credentialTestAccount, 2); err != nil {
		t.Fatal(err)
	}
	if e.locked[role] || e.seen != credentialTestHash() {
		t.Fatal("credential not applied")
	}
	before := len(e.calls)
	if err := m.ApplyIdentity(ctx, "alpha", specs, true, credentialTestAccount, 1); err == nil {
		t.Fatal("stale generation accepted")
	}
	changed := credentialTestSpec()
	changed.Users[0].Revision++
	if err := m.ApplyIdentity(ctx, "alpha", []DatabaseSpec{changed}, true, credentialTestAccount, 2); err == nil {
		t.Fatal("conflicting generation accepted")
	}
	if len(e.calls) != before {
		t.Fatal("stale intent mutated engine")
	}
	if err := m.ApplyIdentity(ctx, "alpha", specs, true, credentialTestAccount, 2); err != nil {
		t.Fatal(err)
	}
	if !e.locked[role] {
		t.Fatal("same intent suspension ignored")
	}
	before = len(e.calls)
	s.failSave = true
	changed.Users[0].Revision = 2
	if err := m.ApplyIdentity(ctx, "alpha", []DatabaseSpec{changed}, false, credentialTestAccount, 3); err == nil {
		t.Fatal("save failure accepted")
	}
	if len(e.calls) != before {
		t.Fatal("failed save mutated engine")
	}
}
func TestCredentialHistoryAndDeletedAccountFence(t *testing.T) {
	ctx := context.Background()
	m, s, e := credentialTestManager()
	d := credentialTestSpec()
	if err := m.ApplyIdentity(ctx, "alpha", []DatabaseSpec{d}, false, credentialTestAccount, 1); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*DatabaseSpec){func(d *DatabaseSpec) { d.Users = nil }, func(d *DatabaseSpec) { d.Users[0].Name = "renamed" }, func(d *DatabaseSpec) { d.Users[0].Revision = 0 }, func(d *DatabaseSpec) { d.Name = "renamed" }, func(d *DatabaseSpec) {
		d.Users[0].PasswordHash = strings.Replace(credentialTestHash(), "AAAA", "AQAA", 1)
	}} {
		bad := credentialTestSpec()
		change(&bad)
		if err := m.PrepareIdentity(ctx, "alpha", []DatabaseSpec{bad}, credentialTestAccount, 2); err == nil {
			t.Fatal("accepted changed history")
		}
	}
	if err := m.PrepareRemoval("alpha", credentialTestAccount, 2); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveAllIdentity(ctx, "alpha", credentialTestAccount, 2); err != nil {
		t.Fatal(err)
	}
	manifest, _ := s.Load("alpha")
	if !manifest.Deleted || len(manifest.Databases) > 0 || len(manifest.Credentials) > 0 || len(manifest.Desired) > 0 {
		t.Fatal("deletion retained secrets or resources")
	}
	if strings.Contains(string(s.data["alpha"]), "SCRAM") {
		t.Fatal("verifier retained after delete")
	}
	before := len(e.calls)
	if err := m.RemoveAllIdentity(ctx, "alpha", credentialTestAccount, 2); err != nil {
		t.Fatal(err)
	}
	if len(e.calls) != before {
		t.Fatal("tombstone probed engine")
	}
	if err := m.ApplyIdentity(ctx, "alpha", []DatabaseSpec{d}, false, credentialTestAccount, 9); err == nil {
		t.Fatal("revived deleted account")
	}
	has, err := m.HasManifest("alpha")
	if err != nil || has {
		t.Fatal("tombstone treated as resource ownership")
	}
}
func TestCredentialUnmanagedRoleCollision(t *testing.T) {
	m, _, e := credentialTestManager()
	d := credentialTestSpec()
	e.roles[databaseCredentialRole(d.Users[0].ID)] = true
	if err := m.ApplyIdentity(context.Background(), "alpha", []DatabaseSpec{d}, false, credentialTestAccount, 1); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("collision: %v", err)
	}
	if len(e.calls) != 0 {
		t.Fatal("collision mutated engine")
	}
}
func TestCredentialReconcilerFencesBeforeBackendAndRuntime(t *testing.T) {
	ctx := context.Background()
	backend := newFakeBackend()
	runner := &fakeRunner{}
	r, _, _, _ := newTestReconciler(t, runner, backend)
	manager, _, pg := credentialTestManager()
	r.cfg.Databases = manager
	req := ApplyAccountRequest{AccountID: credentialTestAccount, Generation: 2, Username: "alpha", Hostname: "alpha.example.test", CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64, Databases: []DatabaseSpec{credentialTestSpec()}}
	if err := r.Apply(ctx, req); err != nil {
		t.Fatal(err)
	}
	calls, sql, process := backend.ensureCalls, len(pg.calls), len(runner.recorded())
	req.Generation = 1
	req.Suspended = true
	if err := r.Apply(ctx, req); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("stale apply: %v", err)
	}
	if backend.ensureCalls != calls || len(pg.calls) != sql || len(runner.recorded()) != process || backend.suspended[LinuxUsername("alpha")] {
		t.Fatal("stale apply changed backend/runtime")
	}
	req.Generation = 2
	req.Databases[0].Users[0].Revision++
	if err := r.Apply(ctx, req); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("conflicting apply: %v", err)
	}
	if backend.ensureCalls != calls || len(runner.recorded()) != process {
		t.Fatal("conflicting apply changed resources")
	}
	if err := r.Delete(ctx, DeleteAccountRequest{Username: "alpha", AccountID: credentialTestAccount, Generation: 2}); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("equal generation delete: %v", err)
	}
	if err := r.Delete(ctx, DeleteAccountRequest{Username: "alpha", AccountID: credentialTestAccount, Generation: 3}); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(ctx, DeleteAccountRequest{Username: "alpha", AccountID: credentialTestAccount, Generation: 3}); err != nil {
		t.Fatal(err)
	}
	req.Generation = 4
	if err := r.Apply(ctx, req); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("deleted account revived: %v", err)
	}
}

func (e *credentialFakeEngine) LockCredential(_ context.Context, role, db, tenant string) error {
	if e.roles[role] {
		e.locked[role] = true
	}
	return nil
}
func TestCredentialBarrierLocksBeforePeerDatabaseFailure(t *testing.T) {
	ctx := context.Background()
	m, _, e := credentialTestManager()
	d := credentialTestSpec()
	if err := m.ApplyIdentity(ctx, "alpha", []DatabaseSpec{d}, false, credentialTestAccount, 1); err != nil {
		t.Fatal(err)
	}
	role := databaseCredentialRole(d.Users[0].ID)
	e.failCreate = true
	d.Users[0].Revision++
	if err := m.ApplyIdentity(ctx, "alpha", []DatabaseSpec{d}, false, credentialTestAccount, 2); err == nil {
		t.Fatal("missing peer database failure")
	}
	if !e.locked[role] {
		t.Fatal("peer database failure left credential unlocked")
	}
}
