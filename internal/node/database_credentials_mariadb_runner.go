package node

import (
	"bufio"
	"io"
	"strings"
)

const mariaCredentialReady = "hn-maria-credential-ready-v1"

// This phase contains no verifier. Session suppression is verified in the same
// connection before the client is allowed to send the sensitive second phase.
// Audit plugins and performance_schema cannot be suppressed reliably per session
// on our supported server; reject them instead of altering global configuration.
const mariaCredentialSessionSettings = "SET SESSION sql_mode='NO_ENGINE_SUBSTITUTION,NO_AUTO_CREATE_USER';\n" +
	"SET SESSION lock_wait_timeout=3;\n" +
	"SET SESSION max_statement_time=5;\n"

const mariaCredentialPrelude = "SET SESSION sql_log_off=1;\n" +
	"SET SESSION sql_log_bin=0;\n" +
	"SET SESSION slow_query_log=0;\n" +
	mariaCredentialSessionSettings +
	"SELECT IF(@@GLOBAL.skip_networking=1 AND @@GLOBAL.performance_schema=0" +
	" AND @@SESSION.sql_log_off=1 AND @@SESSION.sql_log_bin=0 AND @@SESSION.slow_query_log=0" +
	" AND NOT EXISTS(SELECT 1 FROM information_schema.PLUGINS WHERE PLUGIN_STATUS='ACTIVE' AND PLUGIN_TYPE='AUDIT')," +
	"'" + mariaCredentialReady + "','unsafe');\n"

func mariaCredentialSQLPrelude(sql string) string {
	// All statements are generated internally; no request SQL reaches this runner.
	// Keep emergency ACCOUNT LOCK/KILL and catalog reads available if capture is
	// enabled after provisioning. Only these two fixed statements contain hashes.
	if strings.Contains(sql, " IDENTIFIED VIA mysql_native_password USING ") {
		return mariaCredentialPrelude
	}
	return mariaCredentialSessionSettings + "SELECT '" + mariaCredentialReady + "';\n"
}

type mariaCredentialCommandSpec struct {
	args []string
	env  []string
}

func mariaCredentialCommand() mariaCredentialCommandSpec {
	return mariaCredentialCommandSpec{
		args: []string{"--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user=root", "--connect-timeout=2", "--skip-reconnect", "--local-infile=0", "--batch", "--raw", "--skip-column-names", "--unbuffered", "--binary-mode"},
		env:  []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C", "HOME=/nonexistent", "MYSQL_HISTFILE=/dev/null"},
	}
}

type mariaCredentialOutput struct {
	data []byte
}

func (b *mariaCredentialOutput) Write(p []byte) (int, error) {
	if len(p) > credentialOutputLimit-len(b.data) {
		return 0, errMariaCredentialSQL
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

// Keep the write gate separate from process setup so tests can prove that even
// verifier bytes in stdin are withheld until a live connection acknowledges it.
func mariaCredentialExchange(in io.WriteCloser, out io.Reader, sql string) (string, error) {
	defer in.Close()
	if len(sql) == 0 || len(sql) > 16384 || strings.IndexByte(sql, 0) >= 0 {
		return "", errMariaCredentialSQL
	}
	if _, err := io.WriteString(in, mariaCredentialSQLPrelude(sql)); err != nil {
		return "", errMariaCredentialSQL
	}
	reader := bufio.NewReaderSize(out, 1024)
	line, err := reader.ReadSlice('\n')
	if err != nil || string(line) != mariaCredentialReady+"\n" {
		return "", errMariaCredentialSQL
	}
	if _, err = io.WriteString(in, sql+";\n"); err != nil {
		return "", errMariaCredentialSQL
	}
	if err = in.Close(); err != nil {
		return "", errMariaCredentialSQL
	}
	var result mariaCredentialOutput
	if _, err = io.Copy(&result, reader); err != nil {
		return "", errMariaCredentialSQL
	}
	return string(result.data), nil
}
