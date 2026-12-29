//go:build linux

package node

import (
	"context"
	"encoding/json"
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDNSReadableModesIgnoreRootAgentUmask(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root DNS fixture")
	}
	old := unix.Umask(0077)
	defer unix.Umask(old)
	m, _ := dnsManagerFixture(t)
	for _, dir := range []string{m.root, filepath.Join(m.root, "generations")} {
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0755 {
			t.Fatal("named cannot traverse managed root", dir, err)
		}
	}
	in := dnsTestRequest("d")
	out, err := m.Apply(t.Context(), in, false)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
	path := filepath.Join(m.root, "generations", in.ID, in.Zone.Name+".zone")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatal("named cannot read public zone", err)
	}
	info, err = os.Stat(filepath.Join(m.root, "journal"))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("DNS journal is not root private", err)
	}
}

func dnsManagerFixture(t *testing.T) (*DNSManager, *[]string) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root-owned filesystem fixture requires Linux root; uses fake commands only")
	}
	// /tmp is deliberately rejected: a world-writable ancestor is unsafe.
	base, err := os.MkdirTemp("/root", "hosting-native-dns-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	root := filepath.Join(base, "managed")
	if err = initializeDNSRoot(root); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(base, "named.conf")
	if err = os.WriteFile(config, []byte("include \""+filepath.Join(root, "zones.conf")+"\";\n"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := []string{}
	m := &DNSManager{root: root, config: config, run: func(_ context.Context, bin string, args ...string) error {
		calls = append(calls, bin+" "+strings.Join(args, " "))
		return nil
	}, probe: func(context.Context, string, uint32, bool) error { return nil }}
	return m, &calls
}
func dnsTestRequest(suffix string) DNSApplyRequest {
	z, _ := NormalizeDNSZone(dnsTestZone())
	return DNSApplyRequest{ID: "dns_" + strings.Repeat(suffix, 24), Action: "upsert", Zone: z}
}
func TestDNSNativeCRUDReplayAndOwnership(t *testing.T) {
	m, calls := dnsManagerFixture(t)
	ctx := context.Background()
	in := dnsTestRequest("a")
	out, err := m.Apply(ctx, in, false)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
	n := len(*calls)
	again, err := m.Apply(ctx, in, false)
	if err != nil || again != out || len(*calls) != n {
		t.Fatal("replay executed commands", again, err)
	}
	changed := in
	changed.Zone.Serial++
	if _, err = m.Apply(ctx, changed, false); err == nil {
		t.Fatal("operation ID accepted changed body")
	}
	changed.ID = "dns_" + strings.Repeat("b", 24)
	changed.ExpectedVersion = out.Version
	changed.Zone.Records[1].Value = "192.0.2.5"
	changed.Zone, _ = NormalizeDNSZone(changed.Zone)
	out, err = m.Apply(ctx, changed, false)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
	del := DNSApplyRequest{ID: "dns_" + strings.Repeat("c", 24), Action: "delete", Zone: changed.Zone, ExpectedVersion: out.Version}
	out, err = m.Apply(ctx, del, false)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
	catalog, err := m.load()
	if err != nil || len(catalog.Zones) != 0 {
		t.Fatal(catalog, err)
	}
	if err = os.WriteFile(filepath.Join(m.root, "zones.conf"), []byte("// external drift\n"), 0644); err != nil {
		t.Fatal(err)
	}
	next := dnsTestRequest("d")
	n = len(*calls)
	if _, err = m.Apply(ctx, next, false); err == nil || len(*calls) != n {
		t.Fatal("adopted unknown live configuration")
	}
}
func TestDNSNativeValidationRollbackAndRecovery(t *testing.T) {
	t.Run("candidate rejected before publish", func(t *testing.T) {
		m, calls := dnsManagerFixture(t)
		m.run = func(_ context.Context, bin string, args ...string) error {
			*calls = append(*calls, bin)
			if strings.Contains(bin, "named-checkconf") {
				return errors.New("fixture rejection")
			}
			return nil
		}
		in := dnsTestRequest("a")
		out, err := m.Apply(context.Background(), in, false)
		if err != nil || out.Status != "failed" {
			t.Fatal(out, err)
		}
		c, e := m.load()
		if e != nil || len(c.Zones) != 0 {
			t.Fatal("published rejected zone", e)
		}
		n := len(*calls)
		m.Apply(context.Background(), in, false)
		if len(*calls) != n {
			t.Fatal("retried rejected operation")
		}
	})
	t.Run("reload and rollback fail then explicit recovery", func(t *testing.T) {
		m, _ := dnsManagerFixture(t)
		in := dnsTestRequest("a")
		m.probe = func(context.Context, string, uint32, bool) error { return errors.New("unavailable") }
		out, err := m.Apply(context.Background(), in, false)
		if err != nil || out.Status != "uncertain" {
			t.Fatal(out, err)
		}
		next := dnsTestRequest("b")
		if _, err = m.Apply(context.Background(), next, false); err == nil {
			t.Fatal("new operation bypassed recovery")
		}
		m.probe = func(context.Context, string, uint32, bool) error { return nil }
		out, err = m.Apply(context.Background(), in, true)
		if err != nil || out.Status != "failed" {
			t.Fatal("must recognize restored old include", out, err)
		}
		out, err = m.Apply(context.Background(), next, false)
		if err != nil || out.Status != "succeeded" {
			t.Fatal(out, err)
		}
	})
	t.Run("crash after publication", func(t *testing.T) {
		m, _ := dnsManagerFixture(t)
		in := dnsTestRequest("a")
		out, err := m.Apply(context.Background(), in, false)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := readDNSFile(filepath.Join(m.root, "journal", in.ID+".json"), 32<<20)
		if err != nil {
			t.Fatal(err)
		}
		var j dnsJournal
		if err = json.Unmarshal(raw, &j); err != nil {
			t.Fatal(err)
		}
		j.Result.Status = "running"
		m.saveJournal(j)
		out, err = m.Apply(context.Background(), in, false)
		if err != nil || out.Status != "uncertain" {
			t.Fatal(out, err)
		}
		out, err = m.Apply(context.Background(), in, true)
		if err != nil || out.Status != "succeeded" {
			t.Fatal(out, err)
		}
	})
}
func TestDNSNativeRejectsSymlinkHardlinkAndAdoption(t *testing.T) {
	m, _ := dnsManagerFixture(t)
	if err := initializeDNSRoot(m.root); err == nil {
		t.Fatal("adopted existing root")
	}
	target := filepath.Join(m.root, "outside")
	os.WriteFile(target, []byte("secret"), 0600)
	link := filepath.Join(m.root, "linked")
	if err := os.Link(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readDNSFile(link, 128); err == nil {
		t.Fatal("accepted hardlink")
	}
	os.Remove(link)
	os.Symlink(target, link)
	if _, err := readDNSFile(link, 128); err == nil {
		t.Fatal("accepted symlink")
	}
}
