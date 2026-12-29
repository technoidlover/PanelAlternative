package control

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestArchiveManyManifestAndExactReply(t *testing.T) {
	sources := []archiveSource{{"dir", strings.Repeat("a", 64)}, {"file", strings.Repeat("b", 64)}}
	in := fileRequest{Area: "public_html", Destination: "out.zip", Sources: sources}
	if !validArchiveSources(sources, in.Destination) {
		t.Fatal("valid siblings")
	}
	good, _ := json.Marshal(map[string]any{"status": "compressed", "area": in.Area, "destination": in.Destination, "sources": sources})
	if !validFileResponse(good, "compress_many", in) {
		t.Fatal("valid reply")
	}
	for _, bad := range [][]archiveSource{sources[:1], {sources[1], sources[0]}, {{"dir", strings.Repeat("c", 64)}, sources[1]}} {
		reply, _ := json.Marshal(map[string]any{"status": "compressed", "area": in.Area, "destination": in.Destination, "sources": bad})
		if validFileResponse(reply, "compress_many", in) {
			t.Fatal("partial/reordered/stale echo accepted")
		}
	}
	for _, bad := range [][]archiveSource{nil, {sources[0], sources[0]}, {{"dir/a", sources[0].ExpectedVersion}, sources[1]}, {{"../out", sources[0].ExpectedVersion}}} {
		if validArchiveSources(bad, in.Destination) {
			t.Fatal("invalid manifest", bad)
		}
	}
	if validArchiveSources(sources, "dir/inside.zip") || validArchiveSources(sources, "out.tar") {
		t.Fatal("invalid destination")
	}
}

func TestIntegrationArchiveManyScopeAndNoLegacySources(t *testing.T) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("multizip")
	f.step(f.successWorker())
	foreign, _ := f.create("othermzip")
	f.step(f.successWorker())
	key := f.key([]string{"hosting.read", "hosting.files.read", "hosting.files.write"}, aid)
	read := f.key([]string{"hosting.read", "hosting.files.read"}, aid)
	sources := []archiveSource{{"dir", strings.Repeat("a", 64)}, {"file", strings.Repeat("b", 64)}}
	calls := 0
	client := &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Path != "/v1/files" {
			t.Fatal("agent endpoint")
		}
		raw, _ := io.ReadAll(r.Body)
		var p struct {
			Username    string          `json:"username"`
			Operation   string          `json:"operation"`
			Area        string          `json:"area"`
			Destination string          `json:"destination"`
			Sources     []archiveSource `json:"sources"`
			Path        string          `json:"path"`
			Version     string          `json:"expected_version"`
		}
		if json.Unmarshal(raw, &p) != nil || p.Username != "multizip" || p.Operation != "compress_many" || p.Path != "" || p.Version != "" || !reflect.DeepEqual(p.Sources, sources) {
			t.Fatal("wrong agent payload")
		}
		calls++
		reply, _ := json.Marshal(map[string]any{"status": "compressed", "area": p.Area, "destination": p.Destination, "sources": p.Sources})
		return integrationAgentResponse(200, string(reply))
	})}
	f.user = (&Server{Store: f.store, Role: "user", AgentClient: client}).Handler()
	body, _ := json.Marshal(map[string]any{"operation": "compress_many", "area": "public_html", "destination": "out.zip", "sources": sources})
	ep := "/api/v1/hosting-accounts/" + aid + "/files/operations"
	f.request(f.user, "POST", ep, read, "", string(body), 403)
	f.request(f.user, "POST", "/api/v1/hosting-accounts/"+foreign+"/files/operations", key, "", string(body), 404)
	for _, change := range []map[string]any{{"path": "dir"}, {"expected_version": sources[0].ExpectedVersion}, {"mode": "0755"}, {"content_base64": "YQ=="}, {"sources": []archiveSource{}}, {"sources": []archiveSource{sources[0], sources[0]}}, {"destination": "dir/out.zip"}, {"operation": "compress", "path": "file", "expected_version": sources[1].ExpectedVersion}} {
		var bad map[string]any
		_ = json.Unmarshal(body, &bad)
		for k, v := range change {
			bad[k] = v
		}
		b, _ := json.Marshal(bad)
		f.request(f.user, "POST", ep, key, "", string(b), 400)
	}
	f.request(f.user, "POST", ep, key, "", string(body), 200)
	f.request(f.user, "POST", ep, key, "", `{"operation":"compress","area":"public_html","path":"file","destination":"out.zip","expected_version":"`+sources[1].ExpectedVersion+`","sources":null}`, 400)
	if calls != 1 || f.count(`SELECT count(*) FROM audit WHERE account_id=$1 AND action='files.compress_many'`, aid) != 1 {
		t.Fatal("unexpected calls/audit", calls)
	}
}
