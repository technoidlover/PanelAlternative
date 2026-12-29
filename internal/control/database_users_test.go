package control

import (
	"context"
	"strings"
	"testing"
)

func TestDatabasePasswordValidationAndHash(t *testing.T) {
	for _, p := range []string{"", strings.Repeat("a", 15), strings.Repeat("a", 129), "validpassword123 bad", "validpassword123\x7f", "validpassword123é"} {
		if databasePasswordValid(p) {
			t.Fatal("invalid password accepted")
		}
	}
	for _, p := range []string{strings.Repeat("a", 16), strings.Repeat("~", 128), "Mixed#Password'123"} {
		if !databasePasswordValid(p) {
			t.Fatal("valid password rejected")
		}
	}
	a, e := databasePasswordHash(t.Context(), "A-valid-Password!234")
	if e != nil {
		t.Fatal(e)
	}
	b, e := databasePasswordHash(t.Context(), "A-valid-Password!234")
	if e != nil || a == b || !strings.HasPrefix(a, "SCRAM-SHA-256$32768:") {
		t.Fatal("hash randomness or format invalid")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = databasePasswordHash(ctx, "A-valid-Password!234"); e == nil {
		t.Fatal("cancelled hash accepted")
	}
}

func TestDatabasePasswordEngineVerifiers(t *testing.T) {
	h, err := databasePasswordHashForEngine(t.Context(), "mariadb", "password")
	if err != nil || h != "*2470C0C06DEE42FD1618BB99005ADCA2EC9D1E19" {
		t.Fatal("incorrect MariaDB native password verifier")
	}
	if _, err = databasePasswordHashForEngine(t.Context(), "mongodb", "password"); err == nil {
		t.Fatal("unknown engine accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = databasePasswordHashForEngine(ctx, "mariadb", "password"); err == nil {
		t.Fatal("cancelled MariaDB hash accepted")
	}
}
