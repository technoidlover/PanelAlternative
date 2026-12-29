package control

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"golang.org/x/crypto/argon2"
)

const panelPasswordPrefix = "$argon2id$v=19$m=65536,t=3,p=1$"

func panelPasswordValid(password string) bool {
	if len(password) < 16 || len(password) > 128 {
		return false
	}
	for i := range password {
		if password[i] < 33 || password[i] > 126 {
			return false
		}
	}
	return true
}

func panelPasswordParts(encoded string) ([]byte, []byte, bool) {
	if len(encoded) != len(panelPasswordPrefix)+22+1+43 || !strings.HasPrefix(encoded, panelPasswordPrefix) {
		return nil, nil, false
	}
	parts := strings.Split(strings.TrimPrefix(encoded, panelPasswordPrefix), "$")
	if len(parts) != 2 {
		return nil, nil, false
	}
	salt, e1 := base64.RawStdEncoding.Strict().DecodeString(parts[0])
	digest, e2 := base64.RawStdEncoding.Strict().DecodeString(parts[1])
	if e1 != nil || e2 != nil || len(salt) != 16 || len(digest) != 32 || base64.RawStdEncoding.EncodeToString(salt) != parts[0] || base64.RawStdEncoding.EncodeToString(digest) != parts[1] {
		return nil, nil, false
	}
	return salt, digest, true
}

func panelPasswordHash(ctx context.Context, password string) (string, error) {
	if !panelPasswordValid(password) {
		return "", errors.New("invalid panel password")
	}
	select {
	case mailboxHashSlots <- struct{}{}:
	default:
		return "", errMailboxHashBusy
	}
	defer func() { <-mailboxHashSlots }()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	digest := argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return panelPasswordPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(digest), nil
}

// Invalid inputs and unavailable credentials still perform exactly one bounded KDF.
func panelPasswordVerify(ctx context.Context, encoded, password string) (bool, error) {
	select {
	case mailboxHashSlots <- struct{}{}:
	default:
		return false, errMailboxHashBusy
	}
	defer func() { <-mailboxHashSlots }()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	salt, expected, parsed := panelPasswordParts(encoded)
	valid := panelPasswordValid(password)
	if !parsed {
		salt, expected = make([]byte, 16), make([]byte, 32)
	}
	if !valid {
		password = "invalid-password-dummy"
	}
	digest := argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32)
	match := subtle.ConstantTimeCompare(digest, expected) == 1
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return parsed && valid && match, nil
}

func (s *Server) panelPasswordError(w http.ResponseWriter, err error) {
	if errors.Is(err, errMailboxHashBusy) {
		w.Header().Set("Retry-After", "1")
		problem(w, 503, "busy", "password service busy; retry later")
		return
	}
	// Driver errors may contain bound credential values; never log them.
	s.internal(w, errors.New("panel password operation failed"))
}

func panelPasswordUnauthorized(w http.ResponseWriter) {
	problem(w, 401, "unauthorized", "invalid username or password")
}
