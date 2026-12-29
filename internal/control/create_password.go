package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type createPasswordInput struct {
	createAccount
	Password *string `json:"password"`
}

// Inspect decoded top-level keys before selecting the replay fingerprint mode.
// encoding/json also accepts case-folded keys, including escaped spellings.
// Keep the exact original bytes: requests without password retain legacy hashes.
func readCreatePasswordPresence(w http.ResponseWriter, r *http.Request) (bool, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		problem(w, 400, "invalid_json", "invalid or oversized JSON body")
		return false, false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	valid := err == nil && token == json.Delim('{')
	present := false
	for valid && d.More() {
		token, err = d.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			valid = false
			break
		}
		if strings.EqualFold(name, "password") {
			if present {
				valid = false
				break
			}
			present = true
		}
		var value json.RawMessage
		valid = d.Decode(&value) == nil
	}
	if valid {
		token, err = d.Token()
		valid = err == nil && token == json.Delim('}')
	}
	if valid {
		valid = d.Decode(new(any)) == io.EOF
	}
	if !valid {
		problem(w, 400, "invalid_json", "one JSON object with at most one password field required")
		return present, false
	}
	return present, true
}

func (s *Server) insertCreatePassword(ctx context.Context, tx *sql.Tx, aid, encoded string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO panel_credentials(account_id,password_hash,enabled,revision) VALUES($1,$2,true,1)`, aid, encoded)
	return err
}
