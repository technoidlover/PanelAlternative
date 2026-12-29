package extensions

import (
	"strings"
	"testing"
)

func TestManifestRejectsUnknownDuplicateAndInjectedCapabilities(t *testing.T) {
	base := func() Manifest {
		return Manifest{ID: "billing-test", Name: "Billing", Version: "1.0.0", Description: "Fixture", Operations: []string{"list_accounts", "get_job"}}
	}
	if ValidateManifest(base()) != nil {
		t.Fatal("valid manifest rejected")
	}
	for _, change := range []func(*Manifest){func(m *Manifest) { m.ID = "../plugin" }, func(m *Manifest) { m.Version = "latest" }, func(m *Manifest) { m.Name = "bad\nname" }, func(m *Manifest) { m.Description = strings.Repeat("x", 513) }, func(m *Manifest) { m.Operations = []string{"list_accounts", "list_accounts"} }, func(m *Manifest) { m.Operations = []string{"server.manage"} }, func(m *Manifest) { m.Operations = []string{"https://attacker.test"} }} {
		m := base()
		change(&m)
		if ValidateManifest(m) == nil {
			t.Fatal("unsafe declarative manifest accepted")
		}
	}
}
