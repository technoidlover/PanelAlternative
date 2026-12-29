package control

import (
	"fmt"
	"strings"
	"testing"
)

func TestFilePermissionReplyValidation(t *testing.T) {
	in := fileRequest{Area: "public_html", Path: "a", Mode: "0600"}
	good := `{"area":"public_html","path":"a","mode":"0600","status":"permissions_changed"}`
	if !validFileResponse([]byte(good), "chmod", in) {
		t.Fatal("valid permissions rejected")
	}
	for _, pair := range [][2]string{{"0600", "0644"}, {`"a"`, `"wrong"`}, {"permissions_changed", "written"}, {"public_html", "private"}} {
		if validFileResponse([]byte(strings.Replace(good, pair[0], pair[1], 1)), "chmod", in) {
			t.Fatal("false success accepted", pair)
		}
	}
}

func TestIntegrationFilePermissionsScopeVersionAndAudit(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("fileperms")
	f.step(f.successWorker())
	foreign, _ := f.create("otherperms")
	f.step(f.successWorker())
	key := f.key([]string{"hosting.read", "hosting.files.read", "hosting.files.write"}, aid)
	read := f.key([]string{"hosting.read", "hosting.files.read"}, aid)
	calls := 0
	f.fileServer(func(payload map[string]string) (int, string) {
		calls++
		if payload["operation"] != "chmod" || payload["username"] != "fileperms" || payload["mode"] != "0600" || payload["expected_version"] != strings.Repeat("a", 64) || payload["destination"] != "" {
			t.Fatal(payload)
		}
		return 200, `{"status":"permissions_changed","area":"public_html","path":"file","mode":"0600"}`
	})
	ep := "/api/v1/hosting-accounts/" + aid + "/files/operations"
	body := fmt.Sprintf(`{"operation":"chmod","area":"public_html","path":"file","mode":"0600","expected_version":%q}`, strings.Repeat("a", 64))
	f.request(f.user, "POST", ep, read, "", body, 403)
	f.request(f.user, "POST", "/api/v1/hosting-accounts/"+foreign+"/files/operations", key, "", body, 404)
	for _, bad := range []string{
		strings.Replace(body, "0600", "4755", 1), strings.Replace(body, "0600", "644", 1), strings.Replace(body, strings.Repeat("a", 64), "", 1), strings.Replace(body, `"path":"file"`, `"path":"../outside"`, 1), strings.Replace(body, `"mode":"0600"`, `"mode":"0600","destination":"next"`, 1), strings.Replace(body, `"mode":"0600"`, `"mode":"0600","content_base64":"YQ=="`, 1),
	} {
		f.request(f.user, "POST", ep, key, "", bad, 400)
	}
	f.request(f.user, "POST", ep, key, "", body, 200)
	if calls != 1 || f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action='files.chmod'`, aid) != 1 {
		t.Fatal("unexpected agent calls/audit", calls)
	}
}
