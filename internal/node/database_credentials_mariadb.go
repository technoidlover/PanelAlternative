package node

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MariaCredentialSQLRunner must suppress query capture before accepting SQL and
// must never return SQL, verifiers, or native diagnostics in an error.
type MariaCredentialSQLRunner interface {
	RunMariaSQL(context.Context, string) (string, error)
}

var errMariaCredentialSQL = errors.New("MariaDB credential operation failed")

const mariaCredentialPrivileges = "SELECT,INSERT,UPDATE,DELETE,CREATE,DROP,REFERENCES,INDEX,ALTER,CREATE TEMPORARY TABLES,LOCK TABLES"

func (e *NativeDatabaseEngine) mariaCredentialQuery(ctx context.Context, sql string) (string, error) {
	r := e.MariaCredentialSQLRunner
	if r == nil {
		r = nativeMariaCredentialSQLRunner{}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := r.RunMariaSQL(ctx, sql)
	if err != nil || len(out) > credentialOutputLimit {
		return "", errMariaCredentialSQL
	}
	return strings.TrimSpace(out), nil
}

func (e *NativeDatabaseEngine) mariaCredentialExec(ctx context.Context, sql string) error {
	out, err := e.mariaCredentialQuery(ctx, sql)
	if err != nil || out != "" {
		return errMariaCredentialSQL
	}
	return nil
}

func (e *NativeDatabaseEngine) mariaCredentialFlag(ctx context.Context, sql string) (bool, error) {
	out, err := e.mariaCredentialQuery(ctx, sql)
	if err != nil {
		return false, err
	}
	switch out {
	case "1":
		return true, nil
	case "0":
		return false, nil
	default:
		return false, errMariaCredentialSQL
	}
}

func mariaCredentialOwnershipError() error {
	return fmt.Errorf("%w: unexpected MariaDB credential identity or grants", ErrOwnershipViolation)
}

// Only the manager's durable, collision-checked claim authorizes these methods.
// MariaDB 10.11 has no account COMMENT/ATTRIBUTE ownership marker. In particular,
// a caller must never derive ownership from this existence query alone.
func (e *NativeDatabaseEngine) mariaCredentialExists(ctx context.Context, role string) (bool, error) {
	return e.mariaCredentialFlag(ctx, "SELECT IF(EXISTS(SELECT 1 FROM mysql.global_priv WHERE BINARY User="+databaseLiteral(role)+"),1,0)")
}

func mariaCredentialNoDelegation(user string) string {
	u := databaseLiteral(user)
	return "NOT EXISTS(SELECT 1 FROM mysql.roles_mapping WHERE BINARY User=" + u + " OR BINARY Role=" + u + ")" +
		" AND NOT EXISTS(SELECT 1 FROM mysql.proxies_priv WHERE BINARY User=" + u + " OR BINARY Proxied_user=" + u + ")" +
		" AND NOT EXISTS(SELECT 1 FROM mysql.tables_priv WHERE BINARY User=" + u + ")" +
		" AND NOT EXISTS(SELECT 1 FROM mysql.columns_priv WHERE BINARY User=" + u + ")" +
		" AND NOT EXISTS(SELECT 1 FROM mysql.procs_priv WHERE BINARY User=" + u + ")"
}

func mariaCredentialIdentity(user, plugin string) string {
	u := databaseLiteral(user)
	return "(SELECT COUNT(*) FROM mysql.global_priv WHERE BINARY User=" + u + ")=1" +
		" AND EXISTS(SELECT 1 FROM mysql.global_priv WHERE BINARY User=" + u + " AND BINARY Host='localhost'" +
		" AND BINARY JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.plugin'))=" + databaseLiteral(plugin) +
		" AND COALESCE(JSON_EXTRACT(Priv,'$.access'),-1)=0" +
		" AND COALESCE(JSON_LENGTH(JSON_EXTRACT(Priv,'$.auth_or')),0)=0" +
		" AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.is_role')),'false')='false'" +
		" AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.default_role')),'')=''"
}

// A zero-row privilege state is allowed only during interrupted creation. Any
// existing row must already match the entire fixed privilege set, never a subset
// of a foreign grant that could be silently adopted by GRANT.
func mariaCredentialGrantState(role, database string, requireGrant bool) string {
	u := databaseLiteral(role)
	positive := []string{"Select_priv", "Insert_priv", "Update_priv", "Delete_priv", "Create_priv", "Drop_priv", "References_priv", "Index_priv", "Alter_priv", "Create_tmp_table_priv", "Lock_tables_priv"}
	negative := []string{"Grant_priv", "Create_view_priv", "Show_view_priv", "Create_routine_priv", "Alter_routine_priv", "Execute_priv", "Event_priv", "Trigger_priv", "Delete_history_priv"}
	conditions := []string{"BINARY Host='localhost'", "BINARY Db=" + mariaPatternLiteral(database)}
	for _, col := range positive {
		conditions = append(conditions, col+"='Y'")
	}
	for _, col := range negative {
		conditions = append(conditions, col+"='N'")
	}
	count := "<=1"
	if requireGrant {
		count = "=1"
	}
	return "(SELECT COUNT(*) FROM mysql.db WHERE BINARY User=" + u + ")" + count +
		" AND NOT EXISTS(SELECT 1 FROM mysql.db WHERE BINARY User=" + u + " AND NOT (" + strings.Join(conditions, " AND ") + "))"
}

func (e *NativeDatabaseEngine) verifyMariaCredential(ctx context.Context, role, database string, requireGrant bool) error {
	sql := "SELECT IF(" + mariaCredentialIdentity(role, "mysql_native_password") +
		" AND BINARY JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.authentication_string')) REGEXP '^[*][0-9A-F]{40}$'" +
		" AND LENGTH(JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.authentication_string')))=41" +
		" AND JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.account_locked'))='true') AND " +
		mariaCredentialNoDelegation(role) + " AND " + mariaCredentialGrantState(role, database, requireGrant) + ",1,0)"
	ok, err := e.mariaCredentialFlag(ctx, sql)
	if err != nil {
		return err
	}
	if !ok {
		return mariaCredentialOwnershipError()
	}
	return nil
}

// The manifest establishes database ownership. Native checks establish that the
// parent still exists with its original local UID authentication and exact grant.
func (e *NativeDatabaseEngine) verifyMariaCredentialParents(ctx context.Context, database, tenant string) error {
	u := databaseLiteral(tenant)
	sql := "SELECT IF(EXISTS(SELECT 1 FROM information_schema.SCHEMATA WHERE BINARY SCHEMA_NAME=" + databaseLiteral(database) + ") AND " +
		mariaCredentialIdentity(tenant, "unix_socket") +
		" AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(Priv,'$.authentication_string')),'')='')" +
		" AND NOT EXISTS(SELECT 1 FROM mysql.roles_mapping WHERE BINARY User=" + u + " OR BINARY Role=" + u + ")" +
		" AND NOT EXISTS(SELECT 1 FROM mysql.proxies_priv WHERE BINARY User=" + u + " OR BINARY Proxied_user=" + u + ")" +
		" AND EXISTS(SELECT 1 FROM mysql.db WHERE BINARY User=" + u + " AND BINARY Host='localhost' AND BINARY Db=" + mariaPatternLiteral(database) + " AND Grant_priv='N'),1,0)"
	ok, err := e.mariaCredentialFlag(ctx, sql)
	if err != nil {
		return err
	}
	if !ok {
		return mariaCredentialOwnershipError()
	}
	return nil
}

func (e *NativeDatabaseEngine) killMariaCredentialSessions(ctx context.Context, role string) error {
	// ACCOUNT LOCK prevents new authentications. Re-scan to cover connections
	// already authenticating when the lock committed, with a hard work bound.
	for attempt := 0; attempt < 3; attempt++ {
		rows, err := e.mariaCredentialQuery(ctx, "SELECT ID FROM information_schema.PROCESSLIST WHERE BINARY USER="+databaseLiteral(role)+" AND ID<>CONNECTION_ID() ORDER BY ID LIMIT 129")
		if err != nil {
			return err
		}
		if rows == "" {
			return nil
		}
		ids := strings.Split(rows, "\n")
		if len(ids) > 128 {
			return errMariaCredentialSQL
		}
		for _, row := range ids {
			id, err := strconv.ParseUint(row, 10, 64)
			if err != nil || id == 0 || strconv.FormatUint(id, 10) != row {
				return errMariaCredentialSQL
			}
			if err = e.mariaCredentialExec(ctx, "KILL CONNECTION "+row); err != nil {
				// A concurrent close is successful only after a fresh disappearance
				// check; all other failures remain failures, including probe errors.
				alive, probeErr := e.mariaCredentialFlag(ctx, "SELECT IF(EXISTS(SELECT 1 FROM information_schema.PROCESSLIST WHERE ID="+row+"),1,0)")
				if probeErr != nil || alive {
					return errMariaCredentialSQL
				}
			}
		}
	}
	return errMariaCredentialSQL
}

func (e *NativeDatabaseEngine) lockMariaCredentialAccount(ctx context.Context, role string) error {
	if err := e.mariaCredentialExec(ctx, "ALTER USER "+mariaAccount(role)+" ACCOUNT LOCK"); err != nil {
		return err
	}
	return e.killMariaCredentialSessions(ctx, role)
}

func (e *NativeDatabaseEngine) relockMariaCredential(ctx context.Context, role string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	_ = e.lockMariaCredentialAccount(ctx, role)
}

func validateMariaCredentialNames(role, database, tenant string) error {
	if err := validateNativeCredentialNames(role, database, tenant); err != nil {
		return fmt.Errorf("%w: invalid MariaDB credential identity", ErrInvalidInput)
	}
	return nil
}

func (e *NativeDatabaseEngine) ensureMariaCredential(ctx context.Context, role, database, tenant, hash string, suspended bool) (err error) {
	if err = validateMariaCredentialNames(role, database, tenant); err != nil {
		return err
	}
	if ValidateMariaDatabasePasswordHash(hash) != nil {
		return fmt.Errorf("%w: invalid MariaDB password verifier", ErrInvalidInput)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	exists, err := e.mariaCredentialExists(ctx, role)
	if err != nil {
		return err
	}
	if !exists {
		if err = e.verifyMariaCredentialParents(ctx, database, tenant); err != nil {
			return err
		}
		// No IF NOT EXISTS: a collision must fail without adopting its account.
		if err = e.mariaCredentialExec(ctx, "CREATE USER "+mariaAccount(role)+" IDENTIFIED VIA mysql_native_password USING "+databaseLiteral(hash)+" ACCOUNT LOCK"); err != nil {
			return err
		}
	}
	defer func() {
		if err != nil {
			e.relockMariaCredential(ctx, role)
		}
	}()
	if err = e.lockMariaCredentialAccount(ctx, role); err != nil {
		return err
	}
	if err = e.verifyMariaCredentialParents(ctx, database, tenant); err != nil {
		return err
	}
	if err = e.verifyMariaCredential(ctx, role, database, false); err != nil {
		return err
	}
	if err = e.mariaCredentialExec(ctx, "ALTER USER "+mariaAccount(role)+" IDENTIFIED VIA mysql_native_password USING "+databaseLiteral(hash)+" ACCOUNT LOCK"); err != nil {
		return err
	}
	if err = e.mariaCredentialExec(ctx, "GRANT "+mariaCredentialPrivileges+" ON "+mariaIdentifier(mariaGrantPattern(database))+".* TO "+mariaAccount(role)); err != nil {
		return err
	}
	if err = e.verifyMariaCredential(ctx, role, database, true); err != nil {
		return err
	}
	if !suspended {
		err = e.mariaCredentialExec(ctx, "ALTER USER "+mariaAccount(role)+" ACCOUNT UNLOCK")
	}
	return err
}

func (e *NativeDatabaseEngine) lockMariaCredential(ctx context.Context, role, database, tenant string) (err error) {
	if err = validateMariaCredentialNames(role, database, tenant); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	exists, err := e.mariaCredentialExists(ctx, role)
	if err != nil || !exists {
		return err
	}
	defer func() {
		if err != nil {
			e.relockMariaCredential(ctx, role)
		}
	}()
	if err = e.lockMariaCredentialAccount(ctx, role); err != nil {
		return err
	}
	return e.verifyMariaCredential(ctx, role, database, false)
}

func (e *NativeDatabaseEngine) dropMariaCredential(ctx context.Context, role, database, tenant string) (err error) {
	if err = validateMariaCredentialNames(role, database, tenant); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	exists, err := e.mariaCredentialExists(ctx, role)
	if err != nil || !exists {
		return err
	}
	defer func() {
		if err != nil {
			e.relockMariaCredential(ctx, role)
		}
	}()
	if err = e.lockMariaCredentialAccount(ctx, role); err != nil {
		return err
	}
	if err = e.verifyMariaCredential(ctx, role, database, false); err != nil {
		return err
	}
	parentExists, err := e.mariaCredentialFlag(ctx, "SELECT IF(EXISTS(SELECT 1 FROM information_schema.SCHEMATA WHERE BINARY SCHEMA_NAME="+databaseLiteral(database)+"),1,0)")
	if err != nil {
		return err
	}
	if parentExists {
		if err = e.verifyMariaCredentialParents(ctx, database, tenant); err != nil {
			return err
		}
	}
	// Scan all schemas: even a foreign DEFINER dependency must block DROP USER.
	definer := databaseLiteral(role + "@localhost")
	checks := []string{}
	for _, table := range []string{"VIEWS", "TRIGGERS", "ROUTINES", "EVENTS"} {
		checks = append(checks, "NOT EXISTS(SELECT 1 FROM information_schema."+table+" WHERE BINARY DEFINER="+definer+")")
	}
	ok, err := e.mariaCredentialFlag(ctx, "SELECT IF("+strings.Join(checks, " AND ")+",1,0)")
	if err != nil {
		return err
	}
	if !ok {
		return mariaCredentialOwnershipError()
	}
	// DROP USER removes grants only; tables and tenant UID authentication remain.
	return e.mariaCredentialExec(ctx, "DROP USER "+mariaAccount(role))
}
