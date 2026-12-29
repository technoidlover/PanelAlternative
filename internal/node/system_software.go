package node

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hostingnative/internal/systemview"
)

const systemSoftwareOutputLimit = 32 * 1024

func systemSoftwareQueryArgs() []string {
	return []string{"--show", "--showformat=${Package}\t${Version}\t${db:Status-Status}\n", "nginx", "mariadb-server", "postgresql-16", "php8.3-fpm", "bind9", "postfix", "dovecot-core", "openssh-server"}
}

// The binary and every argument are fixed; no shell or caller-supplied package names.
func querySystemSoftware(ctx context.Context) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/dpkg-query", systemSoftwareQueryArgs()...)
	cmd.Env = []string{"LC_ALL=C", "LANG=C", "PATH=/usr/bin:/bin"}
	cmd.WaitDelay = 200 * time.Millisecond
	out := &systemSoftwareBuffer{}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if out.overflow {
		return nil, errors.New("package query output exceeded limit")
	}
	return out.data, err
}

type systemSoftwareBuffer struct {
	data     []byte
	overflow bool
}

func (b *systemSoftwareBuffer) Write(p []byte) (int, error) {
	if len(p) > systemSoftwareOutputLimit-len(b.data) {
		b.overflow = true
		return 0, errors.New("package query output exceeded limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

func collectSystemSoftware(ctx context.Context) []systemview.Section {
	return collectSystemSoftwareWithQuery(ctx, querySystemSoftware)
}

func collectSystemSoftwareWithQuery(ctx context.Context, query func(context.Context) ([]byte, error)) []systemview.Section {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := query(ctx)
	section := systemview.Section{ID: "software-packages", Title: "Installed system packages", Status: "unavailable", Columns: []string{"Package", "Version", "Status"}, Rows: [][]string{}, Note: "Read-only Debian package database query; versions are reported only for installed packages."}
	type installedPackage struct{ version, status string }
	packages := map[string]installedPackage{}
	malformed := len(out) > systemSoftwareOutputLimit
	if !malformed {
		for _, line := range strings.Split(string(out), "\n") {
			if line == "" {
				continue
			}
			fields := strings.Split(line, "\t")
			if len(fields) != 3 {
				malformed = true
				continue
			}
			packages[fields[0]] = installedPackage{fields[1], fields[2]}
		}
	}
	installed := 0
	for _, name := range systemSoftwareQueryArgs()[2:] {
		p, found := packages[name]
		version, status := "", "unavailable: package not installed"
		if found && p.status == "installed" && p.version != "" {
			version, status = systemInspectionText(p.version), "installed"
			installed++
		} else if found {
			status = "unavailable: " + systemInspectionText(p.status)
		} else if err != nil || malformed {
			status = "unavailable: package absent or query failed"
		}
		section.Rows = append(section.Rows, []string{name, version, status})
	}
	if installed > 0 {
		section.Status = "partial"
	}
	if installed == 8 && err == nil && !malformed {
		section.Status = "ok"
	}
	if err != nil {
		section.Note += " Query did not complete successfully; missing packages or an unavailable package database may be the cause."
	}
	if malformed {
		section.Note += " Query output was malformed or exceeded the output limit."
	}
	if ctx.Err() != nil {
		section.Status = "unavailable"
		section.Note = "Package query canceled or timed out."
		for i := range section.Rows {
			section.Rows[i][1] = ""
			section.Rows[i][2] = "unavailable: query canceled or timed out"
		}
	}
	return []systemview.Section{section}
}

// Public metadata still needs to satisfy the wire format's UTF-8 and cell limits.
func systemInspectionText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			r = ' '
		}
		if b.Len()+utf8.RuneLen(r) > 2048 {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
