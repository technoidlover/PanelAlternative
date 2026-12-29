package node

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"strings"
)

type backupProcessFunc func(context.Context, DatabaseBackupRequest, string, []string, io.Reader, io.Writer) error
type nativeBackupExecutor struct{ run backupProcessFunc }

func (e nativeBackupExecutor) process(ctx context.Context, q DatabaseBackupRequest, binary string, args []string, in io.Reader, out io.Writer) error {
	if e.run != nil {
		return e.run(ctx, q, binary, args, in, out)
	}
	return backupProcess(ctx, q, binary, args, in, out)
}

var backupTableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

func backupClient(q DatabaseBackupRequest) (string, []string) {
	role := LinuxUsername(q.Username)
	name := databasePhysicalName(q.Username, q.Name)
	if q.Engine == "postgresql" {
		return "/usr/bin/psql", []string{"-w", "-X", "-q", "-h", "/var/run/postgresql", "-p", "5433", "-U", role, "-d", name, "-v", "ON_ERROR_STOP=1", "-At"}
	}
	return "/usr/bin/mariadb", []string{"--no-defaults", "--binary-mode", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user=" + role, "--database=" + name, "--batch", "--skip-column-names", "--raw", "--max-allowed-packet=16M"}
}
func (e nativeBackupExecutor) query(ctx context.Context, q DatabaseBackupRequest, sql string) (string, error) {
	binary, args := backupClient(q)
	if q.Engine == "postgresql" {
		args = append(args, "-c", sql)
	} else {
		args = append(args, "--execute", sql)
	}
	var b bytes.Buffer
	w := &backupLimitWriter{w: &b, left: 65536}
	if err := e.process(ctx, q, binary, args, nil, w); err != nil || w.exceeded {
		return "", errBackup
	}
	return strings.TrimSpace(b.String()), nil
}

// The supported scope excludes executable schema objects and custom types. The
// dump selects explicit relations, avoiding CREATE SCHEMA public on restore.
const backupPGUnsupported = `SELECT count(*) FROM (
 SELECT 1 FROM pg_namespace WHERE nspname NOT IN ('public','information_schema') AND nspname !~ '^pg_'
 UNION ALL SELECT 1 FROM pg_extension WHERE extname <> 'plpgsql'
 UNION ALL SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public'
 UNION ALL SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND (c.relkind NOT IN ('r','S','i','t') OR c.relispartition OR c.relrowsecurity OR c.relforcerowsecurity)
 UNION ALL SELECT 1 FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND NOT t.tgisinternal
 UNION ALL SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public' AND t.typrelid=0 AND t.typelem=0
 UNION ALL SELECT 1 FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND a.attgenerated<>''
 UNION ALL SELECT 1 FROM pg_collation c JOIN pg_namespace n ON n.oid=c.collnamespace WHERE n.nspname='public'
 UNION ALL SELECT 1 FROM pg_statistic_ext s JOIN pg_namespace n ON n.oid=s.stxnamespace WHERE n.nspname='public'
 UNION ALL SELECT 1 FROM pg_policy
 UNION ALL SELECT 1 FROM pg_largeobject_metadata
 UNION ALL SELECT 1 FROM pg_foreign_server
 UNION ALL SELECT 1 FROM pg_publication
 UNION ALL SELECT 1 FROM pg_event_trigger
 UNION ALL SELECT 1 FROM pg_rewrite r JOIN pg_class c ON c.oid=r.ev_class JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'
 UNION ALL SELECT 1 FROM pg_inherits
 UNION ALL SELECT 1 FROM pg_constraint WHERE contype='f' AND confrelid IN (SELECT c.oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname<>'public')
 ) unsupported`
const backupPGTables = `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','S') ORDER BY c.relname`
const backupMariaUnsupported = `SELECT (
 (SELECT count(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE() AND (TABLE_TYPE<>'BASE TABLE' OR ENGINE<>'InnoDB'))+
 (SELECT count(*) FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA=DATABASE())+
 (SELECT count(*) FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA=DATABASE())+
 (SELECT count(*) FROM information_schema.EVENTS WHERE EVENT_SCHEMA=DATABASE())+
 (SELECT count(*) FROM information_schema.PARTITIONS WHERE TABLE_SCHEMA=DATABASE() AND PARTITION_NAME IS NOT NULL)+
 (SELECT count(*) FROM information_schema.KEY_COLUMN_USAGE WHERE TABLE_SCHEMA=DATABASE() AND REFERENCED_TABLE_SCHEMA<>DATABASE())+
 (SELECT count(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND (EXTRA LIKE '%GENERATED%' OR COLUMN_DEFAULT REGEXP '[a-zA-Z_][a-zA-Z_0-9]* *\\('))
 )`

func (e nativeBackupExecutor) scope(ctx context.Context, q DatabaseBackupRequest) ([]string, error) {
	sql := backupPGUnsupported
	tables := backupPGTables
	if q.Engine == "mariadb" {
		sql = backupMariaUnsupported
		tables = "SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE() ORDER BY TABLE_NAME"
	}
	out, err := e.query(ctx, q, sql)
	if err != nil {
		return nil, err
	}
	if out != "0" {
		return nil, errBackup
	}
	out, err = e.query(ctx, q, tables)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return []string{}, nil
	}
	names := strings.Split(out, "\n")
	if len(names) > 1000 {
		return nil, errBackup
	}
	for _, n := range names {
		if !backupTableName.MatchString(n) {
			return nil, errBackup
		}
	}
	return names, nil
}
func (e nativeBackupExecutor) Empty(ctx context.Context, q DatabaseBackupRequest) error {
	names, err := e.scope(ctx, q)
	if err != nil {
		return err
	}
	if len(names) != 0 {
		return ErrOwnershipViolation
	}
	return nil
}
func (e nativeBackupExecutor) Dump(ctx context.Context, q DatabaseBackupRequest, out io.Writer) error {
	names, err := e.scope(ctx, q)
	if err != nil {
		return err
	}
	var binary string
	var args []string
	if q.Engine == "postgresql" {
		binary = "/usr/bin/pg_dump"
		args = []string{"--no-password", "-h", "/var/run/postgresql", "-p", "5433", "-U", LinuxUsername(q.Username), "-d", databasePhysicalName(q.Username, q.Name), "--format=custom", "--compress=0", "--no-owner", "--no-acl", "--no-security-labels", "--no-tablespaces", "--lock-wait-timeout=2000"}
		if len(names) == 0 {
			args = append(args, "--exclude-schema=*")
		}
		for _, name := range names {
			args = append(args, "--table=public."+pgIdentifier(name))
		}
	} else {
		binary = "/usr/bin/mariadb-dump"
		args = []string{"--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user=" + LinuxUsername(q.Username), "--single-transaction", "--quick", "--hex-blob", "--skip-comments", "--skip-triggers", "--skip-routines", "--skip-events", "--skip-add-drop-table", "--skip-add-locks", "--skip-disable-keys", "--skip-lock-tables", "--skip-extended-insert", "--no-create-db", "--max-allowed-packet=16M", "--net-buffer-length=64K", databasePhysicalName(q.Username, q.Name)}
	}
	if err = e.process(ctx, q, binary, args, nil, out); err != nil {
		return err
	}
	after, err := e.scope(ctx, q)
	if err != nil || strings.Join(names, "\n") != strings.Join(after, "\n") {
		return errBackup
	}
	return nil
}
func (e nativeBackupExecutor) Restore(ctx context.Context, q DatabaseBackupRequest, in io.Reader) error {
	if q.Engine == "postgresql" {
		args := []string{"--no-password", "-h", "/var/run/postgresql", "-p", "5433", "-U", LinuxUsername(q.Username), "-d", databasePhysicalName(q.Username, q.Name), "--no-owner", "--no-acl", "--no-security-labels", "--no-tablespaces", "--single-transaction", "--exit-on-error"}
		return e.process(ctx, q, "/usr/bin/pg_restore", args, in, io.Discard)
	}
	// Only root-owned, checksum-verified output from our fixed dumper reaches here.
	// binary-mode disables client commands, and local-infile closes the remaining
	// client filesystem read primitive. Neither database creation nor USE is dumped.
	binary, args := backupClient(q)
	args = append(args, "--local-infile=0", "--init-command=SET SESSION max_statement_time=20, lock_wait_timeout=2, innodb_lock_wait_timeout=2")
	data, err := backupMariaInput(in)
	if err != nil {
		return err
	}
	return e.process(ctx, q, binary, args, bytes.NewReader(data), io.Discard)
}
