package node

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/systemview"
)

func TestSystemSoftwareQuery(t *testing.T) {
	args := systemSoftwareQueryArgs()
	want := []string{"nginx", "mariadb-server", "postgresql-16", "php8.3-fpm", "bind9", "postfix", "dovecot-core", "openssh-server"}
	if len(args) != 10 || args[0] != "--show" || args[1] != "--showformat=${Package}\t${Version}\t${db:Status-Status}\n" || strings.Join(args[2:], ",") != strings.Join(want, ",") {
		t.Fatalf("unexpected query arguments: %q", args)
	}
	sections := collectSystemSoftwareWithQuery(context.Background(), func(ctx context.Context) ([]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 3*time.Second {
			t.Fatal("query lacks bounded context")
		}
		var out strings.Builder
		for _, name := range want {
			out.WriteString(name + "\t1.2.3-1\tinstalled\n")
		}
		return []byte(out.String()), nil
	})
	if sections[0].Status != "ok" || len(sections[0].Rows) != 8 || sections[0].Rows[0][1] != "1.2.3-1" {
		t.Fatalf("unexpected section: %+v", sections)
	}
	validateInspectionSections(t, "software", sections)
}

func TestSystemSoftwarePartialAndUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name, output, status string
		err                  error
	}{
		{"missing binary", "", "unavailable", errors.New("not found")},
		{"some installed", "nginx\t1.24\tinstalled\npostfix\t3.0\tconfig-files\n", "partial", errors.New("missing packages")},
		{"malformed", "not a package record", "unavailable", nil},
		{"oversized", strings.Repeat("x", systemSoftwareOutputLimit+1), "unavailable", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sections := collectSystemSoftwareWithQuery(context.Background(), func(context.Context) ([]byte, error) { return []byte(tc.output), tc.err })
			if sections[0].Status != tc.status {
				t.Fatalf("status = %s", sections[0].Status)
			}
			for _, row := range sections[0].Rows {
				if row[2] != "installed" && row[1] != "" {
					t.Fatal("fabricated installed version", row)
				}
			}
			validateInspectionSections(t, "software", sections)
		})
	}
}

func TestSystemSoftwareCancellationAndOutputCap(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sections := collectSystemSoftwareWithQuery(ctx, func(ctx context.Context) ([]byte, error) { return nil, ctx.Err() })
	if sections[0].Status != "unavailable" || !strings.Contains(sections[0].Note, "canceled") {
		t.Fatal(sections)
	}
	b := &systemSoftwareBuffer{}
	if _, err := b.Write(make([]byte, systemSoftwareOutputLimit)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("x")); err == nil || !b.overflow || len(b.data) != systemSoftwareOutputLimit {
		t.Fatal("output cap failed")
	}
	validateInspectionSections(t, "software", sections)
}

func TestSystemInspectionText(t *testing.T) {
	text := systemInspectionText("hello\n\x00\u202e" + strings.Repeat("世", 1000) + string([]byte{0xff}))
	sections := []systemview.Section{{ID: "test", Title: "Test", Status: "ok", Columns: []string{"Value"}, Rows: [][]string{{text}}}}
	validateInspectionSections(t, "software", sections)
}

func validateInspectionSections(t *testing.T, kind string, sections []systemview.Section) {
	t.Helper()
	if err := systemview.Validate(systemview.Snapshot{Kind: kind, CollectedAt: time.Now(), Sections: sections}, kind); err != nil {
		t.Fatalf("invalid inspection response: %v; %+v", err, sections)
	}
}
