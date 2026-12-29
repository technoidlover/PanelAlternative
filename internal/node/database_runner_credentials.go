package node

import (
	"context"
	"errors"
	"strings"
)

// DatabaseSQLRunner keeps password verifiers out of process arguments and errors.
type DatabaseSQLRunner interface {
	RunSQL(context.Context, string, string) (string, error)
}

const credentialOutputLimit = 65536

var errCredentialSQL = errors.New("PostgreSQL credential operation failed")

type credentialSQLCommand struct {
	args  []string
	env   []string
	stdin string
}

func credentialCommand(database, sql string) credentialSQLCommand {
	return credentialSQLCommand{
		args: []string{"-u", "postgres", "--", "/usr/bin/psql", "-X", "-q", "-w", "-h", "/var/run/postgresql", "-p", "5433", "-U", "postgres", "-d", database, "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=terse", "-v", "SHOW_CONTEXT=never", "-At", "-f", "-"},
		// An allowlist also removes inherited PG*, PSQL*, loader and shell hooks.
		env:   []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C", "PGCONNECT_TIMEOUT=2", "PSQL_HISTORY=/dev/null", "PGOPTIONS=-c log_statement=none -c log_min_error_statement=panic -c log_error_verbosity=terse -c statement_timeout=5000 -c log_min_duration_statement=-1 -c log_min_duration_sample=-1 -c log_transaction_sample_rate=0"},
		stdin: "SET log_statement='none'; SET log_min_error_statement='panic'; SET log_error_verbosity='terse'; SET statement_timeout='5s'; SET log_min_duration_statement=-1; SET log_min_duration_sample=-1; SET log_transaction_sample_rate=0; SET standard_conforming_strings=on; SET search_path=pg_catalog;\n" + sql + "\n",
	}
}

type credentialOutput struct {
	data     []byte
	exceeded bool
}

func (w *credentialOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := credentialOutputLimit - len(w.data)
	if n > remaining {
		w.exceeded = true
		p = p[:remaining]
	}
	w.data = append(w.data, p...)
	return n, nil
}

func (e *NativeDatabaseEngine) credentialQuery(ctx context.Context, db, sql string) (string, error) {
	runner := e.SQLRunner
	if runner == nil {
		runner = nativeCredentialSQLRunner{}
	}
	out, err := runner.RunSQL(ctx, db, sql)
	if err != nil || len(out) > credentialOutputLimit {
		return "", errCredentialSQL
	}
	return strings.TrimSpace(out), nil
}

func (e *NativeDatabaseEngine) credentialExec(ctx context.Context, db, sql string) error {
	out, err := e.credentialQuery(ctx, db, sql)
	if err != nil {
		return err
	}
	if out != "" {
		return errCredentialSQL
	}
	return nil
}
