package node

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// NativeDatabaseEngine uses only fixed local CLI endpoints, never request SQL.
type NativeDatabaseEngine struct {
	Engine                   string
	Runner                   CommandRunner
	SQLRunner                DatabaseSQLRunner
	MariaCredentialSQLRunner MariaCredentialSQLRunner
}

func databaseLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func pgIdentifier(s string) string    { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func mariaIdentifier(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
func mariaAccount(user string) string { return databaseLiteral(user) + "@'localhost'" }

// GRANT database identifiers are patterns, even when backtick quoted.
func mariaGrantPattern(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, `\`, `\\`), "_", `\_`)
}
func mariaPatternLiteral(name string) string {
	return databaseLiteral(strings.ReplaceAll(mariaGrantPattern(name), `\`, `\\`))
}

func (e *NativeDatabaseEngine) query(ctx context.Context, database, sql string) (string, error) {
	var out []byte
	var err error
	switch e.Engine {
	case "postgresql":
		out, _, err = e.Runner.Run(ctx, "/usr/sbin/runuser", "-u", "postgres", "--", "/usr/bin/psql", "-X", "-q", "-h", "/var/run/postgresql", "-p", "5433", "-U", "postgres", "-d", database, "-v", "ON_ERROR_STOP=1", "-At", "-c", "SET statement_timeout='5s'", "-c", sql)
	case "mariadb":
		out, _, err = e.Runner.Run(ctx, "/usr/bin/mariadb", "--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user=root", "--batch", "--skip-column-names", "--raw", "--execute", "SET SESSION sql_mode='NO_ENGINE_SUBSTITUTION'; SET SESSION lock_wait_timeout=5; SET SESSION max_statement_time=5; "+sql)
	default:
		return "", fmt.Errorf("database engine unavailable")
	}
	// Native output can contain queries, paths, and server configuration. Do not expose it.
	if err != nil {
		return "", fmt.Errorf("%s native database operation failed", e.Engine)
	}
	if len(out) > 65536 {
		return "", fmt.Errorf("%s unexpected native database output", e.Engine)
	}
	return strings.TrimSpace(string(out)), nil
}

func (e *NativeDatabaseEngine) exec(ctx context.Context, database, sql string) error {
	out, err := e.query(ctx, database, sql)
	if err != nil {
		return err
	}
	if out != "" {
		return fmt.Errorf("%s unexpected native database command result", e.Engine)
	}
	return nil
}

func (e *NativeDatabaseEngine) flag(ctx context.Context, sql string) (bool, error) {
	out, err := e.query(ctx, "postgres", sql)
	if err != nil {
		return false, err
	}
	if out == "1" {
		return true, nil
	}
	if out == "0" {
		return false, nil
	}
	return false, fmt.Errorf("%s unexpected native database catalog result", e.Engine)
}

func (e *NativeDatabaseEngine) Probe(ctx context.Context) error {
	ok, err := e.flag(ctx, "SELECT 1")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("database engine unavailable")
	}
	return nil
}

func (e *NativeDatabaseEngine) RoleExists(ctx context.Context, user string) (bool, error) {
	if e.Engine == "postgresql" {
		return e.flag(ctx, "SELECT CASE WHEN EXISTS(SELECT 1 FROM pg_roles WHERE rolname="+databaseLiteral(user)+") THEN 1 ELSE 0 END")
	}
	return e.flag(ctx, "SELECT IF(EXISTS(SELECT 1 FROM mysql.global_priv WHERE User="+databaseLiteral(user)+"),1,0)")
}

func (e *NativeDatabaseEngine) DatabaseExists(ctx context.Context, name string) (bool, error) {
	if e.Engine == "postgresql" {
		return e.flag(ctx, "SELECT CASE WHEN EXISTS(SELECT 1 FROM pg_database WHERE datname="+databaseLiteral(name)+") THEN 1 ELSE 0 END")
	}
	return e.flag(ctx, "SELECT IF(EXISTS(SELECT 1 FROM information_schema.SCHEMATA WHERE SCHEMA_NAME="+databaseLiteral(name)+"),1,0)")
}

func (e *NativeDatabaseEngine) verifyRole(ctx context.Context, user string, owned []string) error {
	var sql string
	if e.Engine == "postgresql" {
		sql = "SELECT CASE WHEN EXISTS(SELECT 1 FROM pg_authid r WHERE r.rolname=" + databaseLiteral(user) + " AND NOT r.rolsuper AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls AND r.rolpassword IS NULL AND NOT EXISTS(SELECT 1 FROM pg_auth_members m WHERE m.member=r.oid OR m.roleid=r.oid)) THEN 1 ELSE 0 END"
	} else {
		allowed := []string{"''"}
		plain := []string{"''"}
		for _, name := range owned {
			allowed = append(allowed, mariaPatternLiteral(name))
			plain = append(plain, databaseLiteral(name))
		}
		u := databaseLiteral(user)
		// Native unix_socket identities must not have a password fallback, alternate
		// host, global privilege, wildcard grant, or grant option.
		sql = "SELECT IF((SELECT COUNT(*) FROM mysql.global_priv WHERE User=" + u + ")=1 AND EXISTS(SELECT 1 FROM mysql.global_priv WHERE User=" + u + " AND Host='localhost' AND JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.plugin'))='unix_socket' AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.authentication_string')),'')='' AND COALESCE(JSON_EXTRACT(Priv,'$.access'),0)=0 AND COALESCE(JSON_LENGTH(JSON_EXTRACT(Priv,'$.auth_or')),0)=0) AND NOT EXISTS(SELECT 1 FROM mysql.db WHERE User=" + u + " AND (Host<>'localhost' OR Grant_priv<>'N' OR Db NOT IN (" + strings.Join(allowed, ",") + "))) AND NOT EXISTS(SELECT 1 FROM mysql.tables_priv WHERE User=" + u + ") AND NOT EXISTS(SELECT 1 FROM mysql.columns_priv WHERE User=" + u + ") AND NOT EXISTS(SELECT 1 FROM mysql.procs_priv WHERE User=" + u + " AND (Host<>'localhost' OR Db NOT IN (" + strings.Join(plain, ",") + ") OR FIND_IN_SET('Grant',Proc_priv)>0)),1,0)"
	}
	ok, err := e.flag(ctx, sql)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: unexpected %s database role identity or grants", ErrOwnershipViolation, e.Engine)
	}
	return nil
}

func (e *NativeDatabaseEngine) EnsureRole(ctx context.Context, user string, suspended bool, owned []string) error {
	exists, err := e.RoleExists(ctx, user)
	if err != nil {
		return err
	}
	if !exists {
		if e.Engine == "postgresql" {
			err = e.exec(ctx, "postgres", "CREATE ROLE "+pgIdentifier(user)+" NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS")
		} else {
			err = e.exec(ctx, "postgres", "CREATE USER "+mariaAccount(user)+" IDENTIFIED VIA unix_socket ACCOUNT LOCK")
		}
		if err != nil {
			return err
		}
	}
	if err = e.verifyRole(ctx, user, owned); err != nil {
		return err
	}
	if e.Engine == "postgresql" {
		state := "LOGIN"
		if suspended {
			state = "NOLOGIN"
		}
		if err = e.exec(ctx, "postgres", "ALTER ROLE "+pgIdentifier(user)+" "+state); err != nil {
			return err
		}
		if suspended {
			return e.terminatePG(ctx, "usename="+databaseLiteral(user))
		}
		return nil
	}
	state := "UNLOCK"
	if suspended {
		state = "LOCK"
	}
	if err = e.exec(ctx, "postgres", "ALTER USER "+mariaAccount(user)+" ACCOUNT "+state); err != nil {
		return err
	}
	if suspended {
		return e.killMariaSessions(ctx, "USER="+databaseLiteral(user))
	}
	return nil
}

func (e *NativeDatabaseEngine) terminatePG(ctx context.Context, predicate string) error {
	rows, err := e.query(ctx, "postgres", "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE "+predicate+" AND pid<>pg_backend_pid()")
	if err != nil {
		return err
	}
	if rows != "" {
		for _, row := range strings.Split(rows, "\n") {
			if row != "t" && row != "f" {
				return fmt.Errorf("unexpected PostgreSQL termination result")
			}
		}
	}
	return nil
}

func (e *NativeDatabaseEngine) killMariaSessions(ctx context.Context, predicate string) error {
	rows, err := e.query(ctx, "postgres", "SELECT ID FROM information_schema.PROCESSLIST WHERE "+predicate+" AND ID<>CONNECTION_ID()")
	if err != nil {
		return err
	}
	if rows == "" {
		return nil
	}
	for _, row := range strings.Split(rows, "\n") {
		id, err := strconv.ParseUint(row, 10, 64)
		if err != nil || id == 0 {
			return fmt.Errorf("unexpected database session identity")
		}
		identity := strconv.FormatUint(id, 10)
		if err = e.exec(ctx, "postgres", "KILL "+identity); err != nil {
			// A session can exit between PROCESSLIST and KILL. Ignore only a
			// confirmed disappearance; permission/engine failures remain errors.
			alive, probeErr := e.flag(ctx, "SELECT IF(EXISTS(SELECT 1 FROM information_schema.PROCESSLIST WHERE ID="+identity+"),1,0)")
			if probeErr != nil {
				return probeErr
			}
			if alive {
				return err
			}
		}
	}
	return nil
}

func (e *NativeDatabaseEngine) verifyPGDatabase(ctx context.Context, name string) error {
	ok, err := e.flag(ctx, "SELECT CASE WHEN EXISTS(SELECT 1 FROM pg_database WHERE datname="+databaseLiteral(name)+" AND datdba=(SELECT oid FROM pg_roles WHERE rolname='postgres')) THEN 1 ELSE 0 END")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: PostgreSQL database owner must remain postgres", ErrOwnershipViolation)
	}
	return nil
}

func (e *NativeDatabaseEngine) EnsureDatabase(ctx context.Context, user, name string) error {
	exists, err := e.DatabaseExists(ctx, name)
	if err != nil {
		return err
	}
	if !exists {
		sql := "CREATE DATABASE " + mariaIdentifier(name)
		if e.Engine == "postgresql" {
			sql = "CREATE DATABASE " + pgIdentifier(name) + " OWNER postgres TEMPLATE template0"
		}
		if err = e.exec(ctx, "postgres", sql); err != nil {
			return err
		}
	}
	if e.Engine == "postgresql" {
		if err = e.verifyPGDatabase(ctx, name); err != nil {
			return err
		}
		if err = e.exec(ctx, "postgres", "REVOKE ALL ON DATABASE "+pgIdentifier(name)+" FROM PUBLIC; GRANT CONNECT,TEMPORARY ON DATABASE "+pgIdentifier(name)+" TO "+pgIdentifier(user)); err != nil {
			return err
		}
		return e.exec(ctx, name, "REVOKE ALL ON SCHEMA public FROM PUBLIC; GRANT USAGE,CREATE ON SCHEMA public TO "+pgIdentifier(user))
	}
	return e.exec(ctx, "postgres", "GRANT SELECT,INSERT,UPDATE,DELETE,CREATE,DROP,REFERENCES,INDEX,ALTER,CREATE TEMPORARY TABLES,LOCK TABLES,EXECUTE,CREATE VIEW,SHOW VIEW,CREATE ROUTINE,ALTER ROUTINE,EVENT,TRIGGER ON "+mariaIdentifier(mariaGrantPattern(name))+".* TO "+mariaAccount(user))
}

func (e *NativeDatabaseEngine) DropDatabase(ctx context.Context, user, name string) error {
	exists, err := e.DatabaseExists(ctx, name)
	if err != nil {
		return err
	}
	if e.Engine == "postgresql" {
		if !exists {
			return nil
		}
		if err = e.verifyPGDatabase(ctx, name); err != nil {
			return err
		}
		if err = e.exec(ctx, "postgres", "ALTER DATABASE "+pgIdentifier(name)+" ALLOW_CONNECTIONS false"); err != nil {
			return err
		}
		if err = e.terminatePG(ctx, "datname="+databaseLiteral(name)); err != nil {
			return err
		}
		return e.exec(ctx, "postgres", "DROP DATABASE "+pgIdentifier(name))
	}
	granted, err := e.flag(ctx, "SELECT IF(EXISTS(SELECT 1 FROM mysql.db WHERE User="+databaseLiteral(user)+" AND Host='localhost' AND Db="+mariaPatternLiteral(name)+"),1,0)")
	if err != nil {
		return err
	}
	if granted {
		if err = e.exec(ctx, "postgres", "REVOKE ALL PRIVILEGES ON "+mariaIdentifier(mariaGrantPattern(name))+".* FROM "+mariaAccount(user)); err != nil {
			return err
		}
	}
	if exists {
		if err = e.killMariaSessions(ctx, "DB="+databaseLiteral(name)); err != nil {
			return err
		}
		return e.exec(ctx, "postgres", "DROP DATABASE "+mariaIdentifier(name))
	}
	return nil
}

func (e *NativeDatabaseEngine) DropRole(ctx context.Context, user string, owned []string) error {
	exists, err := e.RoleExists(ctx, user)
	if err != nil || !exists {
		return err
	}
	if err = e.verifyRole(ctx, user, owned); err != nil {
		return err
	}
	if e.Engine == "postgresql" {
		return e.exec(ctx, "postgres", "DROP ROLE "+pgIdentifier(user))
	}
	return e.exec(ctx, "postgres", "DROP USER "+mariaAccount(user))
}
