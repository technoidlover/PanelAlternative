package control

import "testing"

func TestIntegrationBootstrapRetiredSecretCannotBeReused(t *testing.T) {
	f := newIntegrationFixture(t)
	next := secret()
	if _, err := f.store.RotateBootstrap(f.ctx, f.root, next); err != nil {
		t.Fatal("initial rotation failed")
	}
	cookie, _ := browserIntegrationLogin(t, f, next)
	before := rotationSnapshot(t, f)
	if _, err := f.store.RotateBootstrap(f.ctx, next, f.root); err == nil {
		t.Fatal("retired secret was reused")
	}
	rotationUnchanged(t, f, before)
	rotationStatus(t, browserIntegrationRequest(f.admin, "GET", browserAdminOrigin+"/api/v1/browser/session", browserAdminOrigin, "", "", cookie), 200)
	if err := f.store.Bootstrap(f.ctx, next); err != nil {
		t.Fatal("failed secret reuse damaged the active key")
	}
}
