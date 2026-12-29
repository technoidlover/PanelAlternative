package control

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func testSFTPKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	blob := make([]byte, 51)
	binary.BigEndian.PutUint32(blob[:4], 11)
	copy(blob[4:15], "ssh-ed25519")
	binary.BigEndian.PutUint32(blob[15:19], 32)
	copy(blob[19:], pub)
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)
}

func TestSFTPKeyParsingRejectsOptionsPrivateKeysAndBadWire(t *testing.T) {
	key := testSFTPKey(t)
	canonical, fp, err := parseSFTPPublicKey(key + " laptop@test\n")
	if err != nil || canonical != key || !strings.HasPrefix(fp, "SHA256:") {
		t.Fatal(canonical, fp, err)
	}
	for _, input := range []string{"", "restrict " + key, "command=\"id\" " + key, "ssh-rsa AAAA", "-----BEGIN OPENSSH PRIVATE KEY-----", key + "\n" + key, "ssh-ed25519 AAAA", "ssh-ed25519 " + base64.StdEncoding.EncodeToString(make([]byte, 51))} {
		if _, _, err := parseSFTPPublicKey(input); err == nil {
			t.Fatal("accepted unsafe key input")
		}
	}
}

func TestIntegrationSFTPLifecyclePortsAndScopes(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("sftpone")
	bid, _ := f.create("sftptwo")
	f.step(f.successWorker())
	f.step(f.successWorker())
	endpoint := "/api/v1/hosting-accounts/" + aid + "/sftp"
	reader := f.key([]string{"hosting.read"}, aid)
	other := f.key([]string{"hosting.read"}, bid)
	f.request(f.user, "GET", endpoint, other, "", "", 404)
	f.request(f.user, "POST", endpoint, reader, "sftp-user-denied", `{"enabled":true}`, 405)
	f.request(f.admin, "POST", endpoint, reader, "sftp-scope-denied", `{"enabled":true}`, 403)
	f.request(f.admin, "POST", endpoint, f.root, "sftp-missing-keys", `{"enabled":true}`, 409)
	f.request(f.admin, "POST", endpoint, f.root, "sftp-omitted-enabled", `{}`, 400)
	read := integrationJSON[map[string]any](t, f.request(f.user, "GET", endpoint, reader, "", "", 200))
	if read["enabled"] != false || read["port"] != float64(0) || read["applied"] != nil || read["status_error"] == nil {
		t.Fatal(read)
	}
	key := testSFTPKey(t)
	body, _ := json.Marshal(map[string]string{"name": "laptop", "public_key": key})
	accepted := f.request(f.admin, "POST", endpoint+"/keys", f.root, "sftp-key-create", string(body), 202)
	replay := f.request(f.admin, "POST", endpoint+"/keys", f.root, "sftp-key-create", string(body), 202)
	if integrationJSON[map[string]string](t, accepted)["job_id"] != integrationJSON[map[string]string](t, replay)["job_id"] {
		t.Fatal("key replay duplicated job")
	}
	f.step(f.successWorker())
	f.request(f.admin, "POST", endpoint, f.root, "sftp-enable-first", `{"enabled":true}`, 202)
	d, keys, err := f.store.sftpDesired(f.ctx, aid)
	if err != nil || !d.Enabled || d.Port < 30000 || len(keys) != 1 {
		t.Fatal(d, keys, err)
	}
	port := d.Port
	f.step(f.worker(func(r *http.Request) (*http.Response, error) {
		var p struct {
			SFTP sftpDesired `json:"sftp"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Fatal(err)
		}
		if !p.SFTP.Enabled || p.SFTP.Port != port || len(p.SFTP.PublicKeys) != 1 || p.SFTP.PublicKeys[0] != key {
			t.Fatal(p)
		}
		return integrationAgentResponse(200, `{"status":"applied","quota_over_limit":false}`)
	}))
	f.request(f.admin, "POST", endpoint, f.root, "sftp-disable-first", `{"enabled":false}`, 202)
	f.step(f.successWorker())
	d, _, _ = f.store.sftpDesired(f.ctx, aid)
	if d.Enabled || d.Port != port {
		t.Fatal("disable released port", d)
	}
	second := "/api/v1/hosting-accounts/" + bid + "/sftp"
	f.request(f.admin, "POST", second+"/keys", f.root, "sftp-key-second", string(body), 202)
	f.step(f.successWorker())
	f.request(f.admin, "POST", second, f.root, "sftp-enable-second", `{"enabled":true}`, 202)
	f.step(f.successWorker())
	d2, _, _ := f.store.sftpDesired(f.ctx, bid)
	if d2.Port == port {
		t.Fatal("port reused while disabled")
	}
	f.request(f.admin, "DELETE", second+"/keys/"+keys[0].ID, f.root, "sftp-cross-delete", "", 404)
	f.request(f.admin, "DELETE", endpoint+"/keys/"+keys[0].ID, f.root, "sftp-revoke-key", "", 202)
	f.step(f.successWorker())
	d, _, _ = f.store.sftpDesired(f.ctx, aid)
	if d.Enabled || len(d.PublicKeys) != 0 || d.Port != port {
		t.Fatal(d)
	}
	f.request(f.admin, "POST", endpoint+"/keys", f.root, "sftp-no-key-reuse", string(body), 409)
	f.request(f.admin, "DELETE", "/api/v1/hosting-accounts/"+aid, f.root, "sftp-account-delete", "", 202)
	f.step(f.successWorker())
	d, keys, _ = f.store.sftpDesired(f.ctx, aid)
	if d.Enabled || d.Port != 0 || keys[0].State != "absent" {
		t.Fatal(d, keys)
	}
}

func TestSFTPStatusRejectsForgedHostIdentity(t *testing.T) {
	key := testSFTPKey(t)
	_, fp, _ := parseSFTPPublicKey(key)
	for _, body := range []string{`{"available":true,"running":true}`, fmt.Sprintf(`{"available":true,"running":true,"host_public_key":%q,"host_fingerprint":"SHA256:wrong"}`, key), strings.Repeat("x", 8193)} {
		s := Server{AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) { return integrationAgentResponse(200, body) })}}
		if _, err := s.sftpApplied(t.Context(), "alpha"); err == nil {
			t.Fatal("accepted forged SFTP host identity")
		}
	}
	body, _ := json.Marshal(sftpApplied{Available: true, Running: true, HostPublicKey: key, HostFingerprint: fp})
	s := Server{AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) { return integrationAgentResponse(200, string(body)) })}}
	if _, err := s.sftpApplied(t.Context(), "alpha"); err != nil {
		t.Fatal(err)
	}
}
