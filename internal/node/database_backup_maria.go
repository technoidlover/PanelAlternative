package node

import (
	"bytes"
	"io"
	"strings"
)

// Validate only our dumper's bounded SQL format, never an uploaded SQL file.
// Quoted data is ignored so binary values and client-looking text stay data.
func backupMariaInput(in io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(in, MaxDatabaseBackupBytes+1))
	if err != nil || len(b) == 0 || int64(len(b)) > MaxDatabaseBackupBytes {
		return nil, errBackup
	}
	sandbox := []byte("/*M!999999\\- enable the sandbox mode */")
	if end := bytes.IndexByte(b, '\n'); end >= 0 && bytes.Equal(bytes.TrimSpace(b[:end]), sandbox) {
		b = b[end+1:]
	}
	line := 0
	for _, c := range b {
		if c == '\n' {
			line = 0
		} else {
			line++
			if line > 16<<20 {
				return nil, errBackup
			}
		}
	}
	if err = backupMariaSQL(b, 0); err != nil {
		return nil, err
	}
	return b, nil
}

func backupMariaSQL(b []byte, depth int) error {
	if depth > 4 {
		return errBackup
	}
	for i := 0; i < len(b); {
		c := b[i]
		if c == '\'' || c == '"' || c == '`' {
			quote := c
			i++
			closed := false
			for i < len(b) {
				if b[i] == '\\' {
					i += 2
					continue
				}
				if b[i] == quote {
					i++
					if i < len(b) && b[i] == quote {
						i++
						continue
					}
					closed = true
					break
				}
				i++
			}
			if !closed {
				return errBackup
			}
			continue
		}
		if c == '/' && i+1 < len(b) && b[i+1] == '*' {
			end := bytes.Index(b[i+2:], []byte("*/"))
			if end < 0 {
				return errBackup
			}
			content := b[i+2 : i+2+end]
			prefix := 0
			if bytes.HasPrefix(content, []byte("!")) {
				prefix = 1
			} else if bytes.HasPrefix(content, []byte("M!")) {
				prefix = 2
			}
			if prefix > 0 {
				content = content[prefix:]
				for len(content) > 0 && content[0] >= '0' && content[0] <= '9' {
					content = content[1:]
				}
				content = bytes.TrimSpace(content)
				// Fixed dumper executable comments contain SET session headers only.
				if len(content) < 4 || !strings.EqualFold(string(content[:3]), "SET") || content[3] > ' ' {
					return errBackup
				}
				if err := backupMariaSQL(content, depth+1); err != nil {
					return err
				}
			}
			i += end + 4
			continue
		}
		if c == '#' || (c == '-' && i+2 < len(b) && b[i+1] == '-' && b[i+2] <= ' ') {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			continue
		}
		if c == '\\' {
			return errBackup
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			start := i
			for i < len(b) && ((b[i] >= 'a' && b[i] <= 'z') || (b[i] >= 'A' && b[i] <= 'Z') || (b[i] >= '0' && b[i] <= '9') || b[i] == '_') {
				i++
			}
			switch strings.ToUpper(string(b[start:i])) {
			case "USE", "DATABASE", "SCHEMA", "DELIMITER", "SOURCE", "CONNECT", "SYSTEM", "OUTFILE", "INFILE":
				return errBackup
			}
			continue
		}
		i++
	}
	return nil
}
