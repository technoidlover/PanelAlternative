package control

import (
	"fmt"
	"strings"
	"testing"
)

func TestArchivePreviewReplyValidation(t *testing.T) {
	in := fileRequest{Area: "public_html", Path: "a.zip", ExpectedVersion: strings.Repeat("a", 64)}
	good := fmt.Sprintf(`{"area":"public_html","path":"a.zip","version":%q,"format":"zip","entries":[{"path":"dir","type":"directory","size":0},{"path":"dir/a","type":"file","size":3}],"total_bytes":3}`, in.ExpectedVersion)
	if !validFileResponse([]byte(good), "archive_list", in) {
		t.Fatal("good preview rejected")
	}
	for _, pair := range [][2]string{{`"total_bytes":3`, `"total_bytes":0`}, {`"format":"zip"`, `"format":"tar"`}, {`"dir/a"`, `"../escape"`}, {`"type":"directory","size":0`, `"type":"file","size":0`}, {`"dir/a"`, `"dir"`}, {in.ExpectedVersion, strings.Repeat("b", 64)}} {
		if validFileResponse([]byte(strings.Replace(good, pair[0], pair[1], 1)), "archive_list", in) {
			t.Fatal("bad preview accepted", pair)
		}
	}
	for _, op := range []string{"compress", "extract"} {
		in.Destination = "out"
		status := map[string]string{"compress": "compressed", "extract": "extracted"}[op]
		reply := fmt.Sprintf(`{"area":"public_html","path":"a.zip","destination":"out","status":%q}`, status)
		if !validFileResponse([]byte(reply), op, in) {
			t.Fatal(op)
		}
	}
}

func TestIntegrationArchiveReadPreviewAndWriteIsolation(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("filezip")
	f.step(f.successWorker())
	foreign, _ := f.create("otherzip")
	f.step(f.successWorker())
	key := f.key([]string{"hosting.read", "hosting.files.read", "hosting.files.write"}, aid)
	read := f.key([]string{"hosting.read", "hosting.files.read"}, aid)
	calls := 0
	version := strings.Repeat("a", 64)
	f.fileServer(func(p map[string]string) (int, string) {
		calls++
		if p["username"] != "filezip" || p["expected_version"] != version {
			t.Fatal(p)
		}
		if p["operation"] == "archive_list" {
			return 200, fmt.Sprintf(`{"area":"public_html","path":"a.zip","version":%q,"format":"zip","entries":[],"total_bytes":0}`, version)
		}
		return 200, fmt.Sprintf(`{"area":"public_html","path":"a.zip","destination":%q,"status":%q}`, p["destination"], map[string]string{"compress": "compressed", "extract": "extracted"}[p["operation"]])
	})
	ep := "/api/v1/hosting-accounts/" + aid + "/files"
	query := "/archive?area=public_html&path=a.zip&expected_version=" + version
	f.request(f.user, "GET", ep+query, read, "", "", 200)
	f.request(f.user, "GET", ep+"/archive?area=public_html&path=a.zip", read, "", "", 400)
	f.request(f.user, "GET", "/api/v1/hosting-accounts/"+foreign+"/files"+query, key, "", "", 404)
	for _, op := range []string{"compress", "extract"} {
		body := fmt.Sprintf(`{"operation":%q,"area":"public_html","path":"a.zip","destination":"out.zip","expected_version":%q}`, op, version)
		f.request(f.user, "POST", ep+"/operations", read, "", body, 403)
		f.request(f.user, "POST", ep+"/operations", key, "", strings.Replace(body, "out.zip", "../escape", 1), 400)
		f.request(f.user, "POST", ep+"/operations", key, "", strings.Replace(body, version, "", 1), 400)
		if op == "compress" {
			f.request(f.user, "POST", ep+"/operations", key, "", strings.Replace(body, "out.zip", "out.tar", 1), 400)
		}
		f.request(f.user, "POST", ep+"/operations", key, "", body, 200)
	}
	if calls != 3 || f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action IN ('files.compress','files.extract')`, aid) != 2 {
		t.Fatal("unexpected calls/audit", calls)
	}
}
