package node

import (
	"context"
	"strings"
	"testing"
)

func TestMariaCredentialVerifierEngineAffinity(t *testing.T) {
	h := "*" + strings.Repeat("A", 40)
	if ValidateMariaDatabasePasswordHash(h) != nil {
		t.Fatal("valid MariaDB verifier rejected")
	}
	for _, bad := range []string{"", strings.ToLower(h), h + "\n", h + "A", h[:40], credentialTestHash()} {
		if ValidateMariaDatabasePasswordHash(bad) == nil {
			t.Fatal("invalid MariaDB verifier accepted")
		}
	}
	d := credentialTestSpec()
	d.Engine = "mariadb"
	if ValidateDatabaseSpecs([]DatabaseSpec{d}) == nil {
		t.Fatal("MariaDB accepted PostgreSQL verifier")
	}
	d.Users[0].PasswordHash = h
	if err := ValidateDatabaseSpecs([]DatabaseSpec{d}); err != nil {
		t.Fatal(err)
	}
	d.Engine = "postgresql"
	if ValidateDatabaseSpecs([]DatabaseSpec{d}) == nil {
		t.Fatal("PostgreSQL accepted MariaDB verifier")
	}
}

func TestMixedCredentialManagerLifecycle(t *testing.T) {
	ctx := context.Background()
	m, s, p := credentialTestManager()
	ma := &credentialFakeEngine{fakeDatabaseEngine: newFakeDatabaseEngine(), store: s}
	m.Engines["mariadb"] = ma
	pg := credentialTestSpec()
	my := databaseTestSpec("mariadb", "app")
	my.ID = "db_" + strings.Repeat("c", 24)
	my.Users = []DatabaseUserSpec{{ID: "dbu_" + strings.Repeat("d", 24), Name: "my_writer", State: "present", Revision: 1, PasswordHash: "*" + strings.Repeat("A", 40)}}
	specs := []DatabaseSpec{pg, my}
	if err := m.ApplyIdentity(ctx, "alpha", specs, false, credentialTestAccount, 1); err != nil {
		t.Fatal(err)
	}
	pgRole, myRole := databaseCredentialRole(pg.Users[0].ID), databaseCredentialRole(my.Users[0].ID)
	if p.seen != pg.Users[0].PasswordHash || ma.seen != my.Users[0].PasswordHash || p.locked[pgRole] || ma.locked[myRole] {
		t.Fatal("credential dispatched to wrong engine")
	}
	if err := m.ApplyIdentity(ctx, "alpha", specs, true, credentialTestAccount, 2); err != nil {
		t.Fatal(err)
	}
	if !p.locked[pgRole] || !ma.locked[myRole] {
		t.Fatal("mixed engine suspension incomplete")
	}
	my.Users[0].Revision = 2
	my.Users[0].State = "absent"
	my.Users[0].PasswordHash = ""
	specs = []DatabaseSpec{pg, my}
	if err := m.ApplyIdentity(ctx, "alpha", specs, true, credentialTestAccount, 3); err != nil {
		t.Fatal(err)
	}
	if ma.roles[myRole] || !p.roles[pgRole] {
		t.Fatal("wrong credential engine deleted")
	}
	if !ma.databases[databasePhysicalName("alpha", "app")] {
		t.Fatal("credential deletion removed database")
	}
	if err := m.RemoveAllIdentity(ctx, "alpha", credentialTestAccount, 4); err != nil {
		t.Fatal(err)
	}
	manifest, err := s.Load("alpha")
	if err != nil || !manifest.Deleted || len(manifest.Credentials) > 0 || strings.Contains(string(s.data["alpha"]), "SCRAM") || strings.Contains(string(s.data["alpha"]), "AAAA") {
		t.Fatal("mixed hosting removal retained credentials")
	}
	if len(p.roles) != 0 || len(ma.roles) != 0 || len(p.databases) != 0 || len(ma.databases) != 0 {
		t.Fatal("mixed resources survived hosting removal")
	}
}
