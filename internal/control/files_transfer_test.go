package control

import (
	"fmt"
	"strings"
	"testing"
)

func TestFileTransferReplyValidation(t *testing.T) {
	in := fileRequest{Area: "public_html", Path: "one", Destination: "two"}
	for _, op := range []string{"rename", "move", "copy"} {
		status := map[string]string{"rename": "renamed", "move": "moved", "copy": "copied"}[op]
		body := fmt.Sprintf(`{"area":"public_html","path":"one","destination":"two","status":%q}`, status)
		if !validFileResponse([]byte(body), op, in) {
			t.Fatal(op)
		}
		if validFileResponse([]byte(strings.Replace(body, `"destination":"two"`, `"destination":"wrong"`, 1)), op, in) {
			t.Fatal("wrong destination accepted")
		}
	}
}

func TestIntegrationFileTransferOwnershipVersionAndScope(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("filemove")
	f.step(f.successWorker())
	other, _ := f.create("othermove")
	f.step(f.successWorker())
	key := f.key([]string{"hosting.read", "hosting.files.read", "hosting.files.write"}, aid)
	read := f.key([]string{"hosting.read", "hosting.files.read"}, aid)
	f.fileServer(func(payload map[string]string) (int, string) {
		if payload["username"] != "filemove" || payload["destination"] != "folder/next" || payload["expected_version"] != strings.Repeat("a", 64) {
			t.Fatal(payload)
		}
		return 200, fmt.Sprintf(`{"area":"public_html","path":"source","destination":"folder/next","status":%q}`, map[string]string{"move": "moved", "copy": "copied"}[payload["operation"]])
	})
	ep := "/api/v1/hosting-accounts/" + aid + "/files/operations"
	for _, op := range []string{"move", "copy"} {
		body := fmt.Sprintf(`{"operation":%q,"area":"public_html","path":"source","destination":"folder/next","expected_version":%q}`, op, strings.Repeat("a", 64))
		f.request(f.user, "POST", ep, read, "", body, 403)
		f.request(f.user, "POST", "/api/v1/hosting-accounts/"+other+"/files/operations", key, "", body, 404)
		f.request(f.user, "POST", ep, key, "", strings.Replace(body, strings.Repeat("a", 64), "", 1), 400)
		f.request(f.user, "POST", ep, key, "", strings.Replace(body, "folder/next", "../outside", 1), 400)
		f.request(f.user, "POST", ep, key, "", body, 200)
	}
	if f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action IN ('files.move','files.copy')`, aid) != 2 {
		t.Fatal("missing audit")
	}
}
