package node

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type mariaTestStdin struct {
	bytes.Buffer
	closed bool
}

func (b *mariaTestStdin) Close() error { b.closed = true; return nil }

func TestMariaCredentialStdinWithholdsVerifierUntilSafeAcknowledgement(t *testing.T) {
	sql := "CREATE USER '" + mariaTestRole + "'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + mariaTestHash + "' ACCOUNT LOCK"
	for _, ack := range []string{"", "unsafe\n", "warning\n" + mariaCredentialReady + "\n", strings.Repeat("x", 4096), mariaCredentialReady + "\r\n"} {
		var in mariaTestStdin
		if _, err := mariaCredentialExchange(&in, strings.NewReader(ack), sql); err == nil {
			t.Fatal("unsafe or malformed readiness accepted")
		}
		if strings.Contains(in.String(), mariaTestHash) || strings.Contains(in.String(), "CREATE USER") || !in.closed {
			t.Fatal("verifier-bearing SQL was sent before capture suppression")
		}
		if in.String() != mariaCredentialPrelude {
			t.Fatal("preflight sent unexpected input")
		}
	}
	var in mariaTestStdin
	out, err := mariaCredentialExchange(&in, strings.NewReader(mariaCredentialReady+"\n"), sql)
	if err != nil || out != "" || !strings.HasSuffix(in.String(), sql+";\n") {
		t.Fatal("safe connection did not receive SQL through stdin")
	}
}

func TestMariaCredentialCaptureDriftAllowsLockButBlocksHash(t *testing.T) {
	for _, sql := range []string{
		"ALTER USER '" + mariaTestRole + "'@'localhost' ACCOUNT LOCK",
		"KILL CONNECTION 17",
		"SELECT ID FROM information_schema.PROCESSLIST",
		"DROP USER '" + mariaTestRole + "'@'localhost'",
	} {
		var in mariaTestStdin
		if _, err := mariaCredentialExchange(&in, strings.NewReader(mariaCredentialReady+"\n"), sql); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(in.String(), sql+";\n") {
			t.Fatal("capture drift blocked nonsecret suspension or removal SQL")
		}
		for _, gate := range []string{"sql_log_off", "sql_log_bin", "slow_query_log", "performance_schema", "PLUGINS"} {
			if strings.Contains(in.String(), gate) {
				t.Fatalf("nonsecret operation unnecessarily depends on capture gate %s", gate)
			}
		}
	}
	for _, verb := range []string{"CREATE USER", "ALTER USER"} {
		sql := verb + " '" + mariaTestRole + "'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + mariaTestHash + "' ACCOUNT LOCK"
		var in mariaTestStdin
		if _, err := mariaCredentialExchange(&in, strings.NewReader("unsafe\n"), sql); err == nil || strings.Contains(in.String(), mariaTestHash) {
			t.Fatal("capture drift permitted verifier transmission")
		}
	}
}

func TestMariaCredentialCaptureFailureRelocksExistingAccount(t *testing.T) {
	r := &mariaCredentialMock{t: t, exists: true, granted: true, sessions: []string{"27", ""}}
	r.fail = func(_ context.Context, sql string) error {
		if strings.Contains(sql, " IDENTIFIED VIA mysql_native_password USING ") {
			var in mariaTestStdin
			_, err := mariaCredentialExchange(&in, strings.NewReader("unsafe\n"), sql)
			if strings.Contains(in.String(), mariaTestHash) {
				t.Fatal("verifier reached unsafe connection")
			}
			return err
		}
		return nil
	}
	err := r.engine().ensureMariaCredential(context.Background(), mariaTestRole, mariaTestDB, mariaTestPeer, mariaTestHash, false)
	if err == nil || !r.locked || !mariaTestHasCall(r.calls, "KILL CONNECTION 27") || len(r.sessions) != 0 {
		t.Fatal("capture drift prevented account lock and session cleanup")
	}
}

func TestMariaCredentialFixedCommandAndSessionSettings(t *testing.T) {
	spec := mariaCredentialCommand()
	args := strings.Join(spec.args, " ")
	for _, arg := range []string{"--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user=root", "--skip-reconnect", "--connect-timeout=2", "--local-infile=0", "--unbuffered", "--binary-mode"} {
		if !strings.Contains(args, arg) {
			t.Fatalf("missing fixed local CLI option %s", arg)
		}
	}
	if spec.args[0] != "--no-defaults" || strings.Contains(args, mariaTestHash) || strings.Contains(args, "--execute") || strings.Contains(args, "--host") {
		t.Fatal("CLI can load defaults or expose SQL through arguments")
	}
	allowed := map[string]bool{"PATH": true, "LANG": true, "LC_ALL": true, "HOME": true, "MYSQL_HISTFILE": true}
	for _, entry := range spec.env {
		if !allowed[strings.SplitN(entry, "=", 2)[0]] {
			t.Fatal("environment contains an unapproved hook")
		}
	}
	for _, required := range []string{"SET SESSION sql_log_off=1", "SET SESSION sql_log_bin=0", "SET SESSION slow_query_log=0", "@@SESSION.sql_log_off=1", "@@SESSION.sql_log_bin=0", "@@SESSION.slow_query_log=0", "@@GLOBAL.skip_networking=1", "@@GLOBAL.performance_schema=0", "PLUGIN_TYPE='AUDIT'", "NO_AUTO_CREATE_USER", "lock_wait_timeout=3", "max_statement_time=5"} {
		if !strings.Contains(mariaCredentialPrelude, required) {
			t.Fatalf("missing capture or timeout check %s", required)
		}
	}
	if strings.Contains(mariaCredentialPrelude, "SET GLOBAL") || strings.Contains(mariaCredentialPrelude, "NO_BACKSLASH_ESCAPES") || strings.Contains(mariaCredentialPrelude, mariaTestHash) {
		t.Fatal("preflight modifies global settings or breaks escaped grant patterns")
	}
}

func TestMariaCredentialExchangeBoundsAndRedacts(t *testing.T) {
	for _, reply := range []string{strings.Repeat("a", credentialOutputLimit), strings.Repeat("a", credentialOutputLimit+1)} {
		var in mariaTestStdin
		out, err := mariaCredentialExchange(&in, strings.NewReader(mariaCredentialReady+"\n"+reply), "SELECT 1")
		if len(reply) == credentialOutputLimit && (err != nil || len(out) != credentialOutputLimit) {
			t.Fatal("bounded output rejected")
		}
		if len(reply) > credentialOutputLimit && (err == nil || out != "") {
			t.Fatal("oversize output escaped cap")
		}
	}
	for _, sql := range []string{"", strings.Repeat("a", 16385), "SELECT\x00 1"} {
		var in mariaTestStdin
		if _, err := mariaCredentialExchange(&in, strings.NewReader(""), sql); err == nil || in.Len() != 0 {
			t.Fatal("invalid stdin request accepted")
		}
	}
	_, err := mariaCredentialExchange(mariaFailingStdin{}, strings.NewReader(""), "SELECT 1")
	if err == nil || strings.Contains(err.Error(), mariaTestHash) {
		t.Fatal("stdin failure exposed native diagnostics")
	}
	engine := &NativeDatabaseEngine{MariaCredentialSQLRunner: mariaCredentialMockFunc(func(context.Context, string) (string, error) {
		return strings.Repeat("x", credentialOutputLimit+1), nil
	})}
	if out, err := engine.mariaCredentialQuery(context.Background(), "SELECT 1"); err == nil || out != "" {
		t.Fatal("injected SQL runner bypassed output cap")
	}
}

type mariaFailingStdin struct{}

func (mariaFailingStdin) Write([]byte) (int, error) {
	return 0, errors.New("native SQL " + mariaTestHash)
}

func (mariaFailingStdin) Close() error { return nil }

var _ io.WriteCloser = (*mariaTestStdin)(nil)
