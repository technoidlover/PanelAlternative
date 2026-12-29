package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const processTestBoot = "01234567-89ab-cdef-0123-456789abcdef"
const processTestBody = `{"pid":12345,"start_time_ticks":123,"boot_id":"01234567-89ab-cdef-0123-456789abcdef","signal":"TERM","confirmation":"12345"}`

func TestProcessActionStrictInputAndGlobalGuard(t *testing.T) {
	for _, raw := range []string{`{}`, `null`, strings.Replace(processTestBody, `"pid":12345`, `"pid":12345,"pid":2`, 1), strings.Replace(processTestBody, `"confirmation":"12345"`, `"confirmation":"012345"`, 1), strings.Replace(processTestBody, `"signal":"TERM"`, `"signal":"INT"`, 1), strings.Replace(processTestBody, `"start_time_ticks":123`, `"start_time_ticks":0`, 1), strings.Replace(processTestBody, `"pid":12345`, `"PID":12345`, 1)} {
		_, _, ok := decodeAdminProcess(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(raw)))
		if ok {
			t.Fatal("accepted malformed body")
		}
	}
	for _, tc := range []struct {
		role string
		p    principal
	}{{"user", principal{Scopes: []string{"*"}}}, {"admin", principal{AccountID: "host_other", Scopes: []string{"*"}}}, {"admin", principal{Scopes: []string{"server.read"}}}} {
		s := &Server{Role: tc.role}
		r := httptest.NewRequest("POST", "/api/v1/admin/process-actions", strings.NewReader(processTestBody))
		r = r.WithContext(context.WithValue(r.Context(), principalContext{}, tc.p))
		w := httptest.NewRecorder()
		s.createAdminProcessAction(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	s := &Server{Role: "admin"}
	r := httptest.NewRequest("POST", "https://localhost:2087/api/v1/admin/process-actions", strings.NewReader(processTestBody))
	r = r.WithContext(context.WithValue(r.Context(), principalContext{}, principal{Scopes: []string{"*"}, Browser: true, CSRFToken: strings.Repeat("a", 64)}))
	w := httptest.NewRecorder()
	s.createAdminProcessAction(w, r)
	if w.Code != 403 {
		t.Fatal("missing CSRF accepted", w.Code)
	}
}
func processControlFixture(t *testing.T) (*integrationFixture, *Server, http.Handler, string) {
	f := newIntegrationFixture(t)
	aid, _ := f.create("processfixture")
	f.step(f.successWorker())
	s := &Server{Store: f.store, Role: "admin"}
	m := http.NewServeMux()
	m.HandleFunc("POST /api/v1/admin/process-actions", require("server.processes.kill", s.createAdminProcessAction))
	return f, s, s.authorize(m), aid
}
func fakeProcessReply(in adminProcessRPC, status string) string {
	out := adminProcessAction{OperationID: in.ID, PID: in.PID, StartTimeTicks: in.StartTimeTicks, BootID: in.BootID, Signal: in.Signal, UID: 2001, Username: "processfixture", AccountID: in.AccountID, Status: status}
	raw, _ := json.Marshal(out)
	return string(raw)
}
func TestIntegrationProcessAcceptanceAuditReplayAndPIDIdentity(t *testing.T) {
	f, s, h, aid := processControlFixture(t)
	var signals atomic.Int32
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		var in adminProcessRPC
		if e := json.NewDecoder(r.Body).Decode(&in); e != nil {
			t.Fatal(e)
		}
		if r.URL.Path != "/v1/process-actions" || r.Method != "POST" {
			t.Fatal("unexpected native RPC")
		}
		status := "eligible"
		if in.Mode == "signal" {
			signals.Add(1)
			status = "signal_delivered"
			if in.AccountID != aid || in.UID != 2001 {
				t.Fatal(in)
			}
			if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'process.signal.accept:%'`) != (1) {
				t.Fatal("signal preceded durable acceptance/audit")
			}
		}
		return integrationAgentResponse(200, fakeProcessReply(in, status))
	})}
	first := f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-request-01", processTestBody, 200)
	out := integrationJSON[adminProcessAction](t, first)
	if out.Status != "signal_delivered" || out.AccountID != aid || !adminProcessOperationID.MatchString(out.OperationID) {
		t.Fatal(out)
	}
	s.AgentClient = nil
	again := f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-request-01", processTestBody, 200)
	if again.Body.String() != first.Body.String() || signals.Load() != 1 {
		t.Fatal("replay dispatched another PID signal")
	}
	f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-request-01", strings.Replace(processTestBody, `"TERM"`, `"KILL"`, 1), 409)
	if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'process.signal.result:%'`) != 1 {
		t.Fatal("missing terminal audit")
	}
}
func TestIntegrationProcessAmbiguousNativeResponseResumesSameID(t *testing.T) {
	f, s, h, _ := processControlFixture(t)
	var ids []string
	attempts := 0
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		var in adminProcessRPC
		json.NewDecoder(r.Body).Decode(&in)
		if in.Mode == "inspect" {
			return integrationAgentResponse(200, fakeProcessReply(in, "eligible"))
		}
		ids = append(ids, in.ID)
		attempts++
		if attempts == 1 {
			return nil, errors.New("transport outcome unknown")
		}
		return integrationAgentResponse(200, fakeProcessReply(in, "signal_delivered"))
	})}
	f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-uncertain-01", processTestBody, 202)
	f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-uncertain-01", processTestBody, 200)
	if len(ids) != 2 || ids[0] != ids[1] {
		t.Fatal("ambiguous retry changed native identity", ids)
	}
}
func TestIntegrationProcessAcceptanceAuditFailureCannotSignal(t *testing.T) {
	f, s, h, _ := processControlFixture(t)
	var signaled bool
	f.exec(`CREATE FUNCTION reject_process_accept() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action LIKE 'process.signal.accept:%' THEN RAISE EXCEPTION 'reject test audit' USING ERRCODE='23514'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_process_accept BEFORE INSERT ON audit FOR EACH ROW EXECUTE FUNCTION reject_process_accept()`)
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		var in adminProcessRPC
		json.NewDecoder(r.Body).Decode(&in)
		if in.Mode == "signal" {
			signaled = true
		}
		return integrationAgentResponse(200, fakeProcessReply(in, "eligible"))
	})}
	f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-audit-fail", processTestBody, 500)
	if signaled || f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key='process-audit-fail'`) != 0 {
		t.Fatal("uncommitted acceptance signaled a process")
	}
}

func TestIntegrationProcessBrowserCSRFAndScope(t *testing.T) {
	f, s, h, aid := processControlFixture(t)
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		var in adminProcessRPC
		if e := json.NewDecoder(r.Body).Decode(&in); e != nil {
			t.Fatal(e)
		}
		status := "eligible"
		if in.Mode == "signal" {
			status = "signal_delivered"
		}
		return integrationAgentResponse(200, fakeProcessReply(in, status))
	})}
	cookie, session := browserIntegrationLogin(t, f, f.root)
	endpoint := browserAdminOrigin + "/api/v1/admin/process-actions"
	integrationStatus(t, browserIntegrationRequest(h, "POST", endpoint, browserAdminOrigin, "", processTestBody, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(h, "POST", endpoint, "https://attacker.test", session.CSRF, processTestBody, cookie), 403)
	integrationStatus(t, browserIntegrationRequest(h, "POST", endpoint, browserAdminOrigin, session.CSRF, processTestBody, cookie), 200)
	limited := f.key([]string{"server.read"}, "")
	f.request(h, "POST", "/api/v1/admin/process-actions", limited, "process-denied-key", processTestBody, 403)
	bound := f.key([]string{"hosting.read"}, aid)
	f.exec(`UPDATE api_keys SET scopes='["server.processes.kill"]'::jsonb WHERE secret_hash=$1`, hash(bound))
	f.request(h, "POST", "/api/v1/admin/process-actions", bound, "process-bound-denied", processTestBody, 403)
}

func TestProcessAgentContractAndResponseSanitization(t *testing.T) {
	var in adminProcessInput
	if e := json.Unmarshal([]byte(processTestBody), &in); e != nil {
		t.Fatal(e)
	}
	req := adminProcessRPC{adminProcessInput: in, ID: "prc_" + strings.Repeat("a", 32), Mode: "inspect"}
	s := &Server{AgentClient: &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		var body map[string]json.RawMessage
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
			t.Fatal(e)
		}
		if len(body) != 7 || body["uid"] != nil || body["confirmation"] == nil {
			t.Fatal("inspect RPC lost strict body shape")
		}
		return integrationAgentResponse(200, fakeProcessReply(req, "eligible"))
	})}}
	out, e := s.processAgent(context.Background(), req)
	if e != nil || out.Status != "eligible" {
		t.Fatal(out, e)
	}
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		return integrationAgentResponse(200, strings.Replace(fakeProcessReply(req, "eligible"), `"status":"eligible"`, `"status":"eligible","argv":"SECRET"`, 1))
	})}
	_, e = s.processAgent(context.Background(), req)
	var failure *adminProcessFailure
	if !errors.As(e, &failure) || failure.status != 503 {
		t.Fatal(e)
	}
	s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
		return integrationAgentResponse(403, `{"code":"protected_process","error":"DO_NOT_EXPOSE_NATIVE_SECRET"}`)
	})}
	_, e = s.processAgent(context.Background(), req)
	w := httptest.NewRecorder()
	processAPIError(w, e)
	if w.Code != 403 || strings.Contains(w.Body.String(), "SECRET") {
		t.Fatal(w.Code, w.Body.String())
	}
}

// Regression for migration 6: terminal native HTTP failures must replace the
// durable 202 acceptance with their exact status/body, rather than silently
// rolling back on the old response-ledger 200/201/202 constraint.
func TestIntegrationProcessTerminalFailurePersistenceAndReplay(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		code   string
	}{
		{"protected", 403, "protected_process"},
		{"stale_start", 409, "process_identity_changed"},
		{"stale_boot", 409, "boot_identity_changed"},
		{"gone", 410, "process_gone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, s, h, aid := processControlFixture(t)
			var inspected, attempted atomic.Int32
			s.AgentClient = &http.Client{Transport: integrationTransport(func(r *http.Request) (*http.Response, error) {
				var in adminProcessRPC
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Fatal(err)
				}
				if in.Mode == "inspect" {
					inspected.Add(1)
					return integrationAgentResponse(200, fakeProcessReply(in, "eligible"))
				}
				attempted.Add(1)
				if f.count(`SELECT count(*) FROM plan_idempotency WHERE request_key='process-terminal-failure' AND status=202`) != 1 {
					t.Fatal("native failure preceded committed acceptance")
				}
				raw, _ := json.Marshal(map[string]string{"code": tc.code, "error": "DO_NOT_EXPOSE_NATIVE_SECRET"})
				return integrationAgentResponse(tc.status, string(raw))
			})}
			first := f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-terminal-failure", processTestBody, tc.status)
			out := integrationJSON[adminProcessAction](t, first)
			if out.Status != "rejected" || out.Code != tc.code || out.AccountID != aid || !adminProcessOperationID.MatchString(out.OperationID) {
				t.Fatal(out)
			}
			if strings.Contains(first.Body.String(), "SECRET") {
				t.Fatal("native error leaked")
			}
			var storedStatus int
			var stored []byte
			if err := f.store.DB.QueryRowContext(f.ctx, `SELECT status,response FROM plan_idempotency WHERE request_key='process-terminal-failure'`).Scan(&storedStatus, &stored); err != nil {
				t.Fatal(err)
			}
			var persisted adminProcessAction
			if err := json.Unmarshal(stored, &persisted); err != nil {
				t.Fatal(err)
			}
			if storedStatus != tc.status || persisted.Status != "rejected" || persisted.Code != tc.code || persisted.OperationID != out.OperationID {
				t.Fatalf("terminal failure was not persisted: status=%d record=%+v", storedStatus, persisted)
			}
			if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'process.signal.accept:%'`) != 1 || f.count(`SELECT count(*) FROM audit WHERE action LIKE 'process.signal.result:%:rejected'`) != 1 {
				t.Fatal("missing/duplicated acceptance or rejection audit")
			}
			s.AgentClient = nil // A final replay must not inspect or signal any PID again.
			replay := f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-terminal-failure", processTestBody, tc.status)
			if replay.Body.String() != first.Body.String() || inspected.Load() != 1 || attempted.Load() != 1 {
				t.Fatal("terminal replay changed response or dispatched native work")
			}
			f.request(h, "POST", "/api/v1/admin/process-actions", f.root, "process-terminal-failure", strings.Replace(processTestBody, `"TERM"`, `"KILL"`, 1), 409)
			if f.count(`SELECT count(*) FROM audit WHERE action LIKE 'process.signal.result:%'`) != 1 {
				t.Fatal("terminal replay added result audit")
			}
		})
	}
}
