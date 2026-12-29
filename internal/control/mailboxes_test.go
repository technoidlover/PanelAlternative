package control

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func TestMailboxPasswordHash(t *testing.T) {
	const password = "Synthetic-test-password!"
	a, err := mailboxPasswordHash(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	b, err := mailboxPasswordHash(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || strings.Contains(a, password) || !strings.HasPrefix(a, "{ARGON2ID}$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Fatal("invalid password representation")
	}
	parts := strings.Split(a, "$")
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) != 16 {
		t.Fatal("invalid salt")
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) != 32 {
		t.Fatal("invalid digest")
	}
	if subtle.ConstantTimeCompare(argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32), want) != 1 {
		t.Fatal("hash does not verify")
	}
}

func TestMailboxInputBounds(t *testing.T) {
	for _, p := range []string{"short", strings.Repeat("a", 129), "with space password", "with\nnewlines!", "nonascii-é-password"} {
		if mailboxPasswordValid(p) {
			t.Fatal("accepted invalid password")
		}
	}
	if !mailboxPasswordValid("Valid-password-12!") {
		t.Fatal("rejected valid password")
	}
	for _, p := range []string{"UPPER", "../mail", ":inject", "user@example.com", strings.Repeat("a", 65), ""} {
		if mailboxLocalPattern.MatchString(p) {
			t.Fatalf("accepted local-part %q", p)
		}
	}
	for _, p := range []string{"info", "a.b-c_d", "test123"} {
		if !mailboxLocalPattern.MatchString(p) {
			t.Fatal(p)
		}
	}
}
