package control

import (
	"net/http"
	"strings"
	"testing"
)

func TestIntegrationAdminServiceQueueReplayAndNativeResult(t *testing.T) {
	f := newIntegrationFixture(t)
	body := `{"service":"nginx","action":"reload","confirmation":"nginx"}`
	w := f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.root, "service-reload-01", body, 202)
	first := integrationJSON[map[string]string](t, w)
	replayed := f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.root, "service-reload-01", body, 202)
	if replayed.Body.String() != w.Body.String() {
		t.Fatal("replay differs")
	}
	f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.root, "service-reload-01", strings.ReplaceAll(body, "reload", "restart"), 409)
	f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.root, "service-reload-02", body, 409)
	worker := NewWorker(f.store, "ignored")
	worker.Client = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		return integrationAgentResponse(200, `{"id":"`+first["operation_id"]+`","service":"nginx","action":"reload","status":"succeeded","error":""}`)
	})}
	if err := worker.serviceActionStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	o := integrationJSON[adminServiceOperation](t, f.request(f.admin, "GET", "/api/v1/admin/service-actions/"+first["operation_id"], f.root, "", "", 200))
	if o.Status != "succeeded" || o.Error != "" {
		t.Fatal(o)
	}
	f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.root, "service-reload-03", body, 202)
	f.request(f.user, "GET", "/api/v1/admin/services", f.root, "", "", 403)
	f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.key([]string{"server.read"}, ""), "read-only-service-01", body, 403)
}

func TestIntegrationAdminServiceRejectsUnmanagedAndUncertainNativeReply(t *testing.T) {
	f := newIntegrationFixture(t)
	for _, body := range []string{`{"service":"hosting-panel","action":"restart","confirmation":"hosting-panel"}`, `{"service":"nginx","action":"enable","confirmation":"nginx"}`, `{"service":"nginx","action":"stop","confirmation":"wrong"}`} {
		f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.root, id("invalid_"), body, 400)
	}
	w := f.request(f.admin, "POST", "/api/v1/admin/service-actions", f.root, "uncertain-native-01", `{"service":"nginx","action":"reload","confirmation":"nginx"}`, 202)
	oid := integrationJSON[map[string]string](t, w)["operation_id"]
	worker := NewWorker(f.store, "ignored")
	worker.Client = &http.Client{Transport: integrationTransport(func(*http.Request) (*http.Response, error) {
		return integrationAgentResponse(200, `{"id":"another","service":"nginx","action":"reload","status":"succeeded"}`)
	})}
	if err := worker.serviceActionStep(f.ctx); err != nil {
		t.Fatal(err)
	}
	o := integrationJSON[adminServiceOperation](t, f.request(f.admin, "GET", "/api/v1/admin/service-actions/"+oid, f.root, "", "", 200))
	if o.Status != "uncertain" {
		t.Fatal(o)
	}
}
