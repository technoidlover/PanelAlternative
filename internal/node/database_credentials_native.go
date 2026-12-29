package node

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var nativeCredentialRolePattern = regexp.MustCompile(`^hnu_[a-f0-9]{24}$`)

var _ DatabaseCredentialEngine = (*NativeDatabaseEngine)(nil)

func validateNativeCredentialNames(role, database, tenant string) error {
	username := strings.TrimPrefix(tenant, "hp_")
	if !nativeCredentialRolePattern.MatchString(role) || tenant != LinuxUsername(username) || ValidateUsername(username) != nil {
		return fmt.Errorf("%w: invalid PostgreSQL credential identity", ErrInvalidInput)
	}
	prefix := "hn_" + username + "_"
	if !strings.HasPrefix(database, prefix) || !databaseLabelPattern.MatchString(strings.TrimPrefix(database, prefix)) {
		return fmt.Errorf("%w: invalid PostgreSQL credential database", ErrInvalidInput)
	}
	return nil
}

func credentialRoleMarker(database, tenant string) string {
	return "hosting-native:credential:v1:" + tenant + ":" + database
}

// Only the immutable native marker authorizes locking a preexisting role. Full
// verification deliberately follows NOLOGIN so drift cannot keep a login open.
func (e *NativeDatabaseEngine) credentialClaimedRole(ctx context.Context, role, database, tenant string) (bool, error) {
	sql := "SELECT COALESCE((SELECT CASE WHEN shobj_description(oid,'pg_authid')=" + databaseLiteral(credentialRoleMarker(database, tenant)) + " THEN 'owned' ELSE 'unmanaged' END FROM pg_authid WHERE rolname=" + databaseLiteral(role) + "),'missing')"
	out, err := e.credentialQuery(ctx, "postgres", sql)
	if err != nil {
		return false, err
	}
	switch out {
	case "missing":
		return false, nil
	case "owned":
		return true, nil
	default:
		return false, fmt.Errorf("%w: PostgreSQL credential role is unmanaged", ErrOwnershipViolation)
	}
}

func (e *NativeDatabaseEngine) credentialFlag(ctx context.Context, sql string) (bool, error) {
	out, err := e.credentialQuery(ctx, "postgres", sql)
	if err != nil {
		return false, err
	}
	switch out {
	case "1":
		return true, nil
	case "0":
		return false, nil
	default:
		return false, errCredentialSQL
	}
}

func (e *NativeDatabaseEngine) credentialDatabaseExists(ctx context.Context, database string) (bool, error) {
	return e.credentialFlag(ctx, "SELECT CASE WHEN EXISTS(SELECT 1 FROM pg_database WHERE datname="+databaseLiteral(database)+") THEN 1 ELSE 0 END")
}

func (e *NativeDatabaseEngine) verifyCredentialParents(ctx context.Context, database, tenant string) error {
	d, t := databaseLiteral(database), databaseLiteral(tenant)
	ok, err := e.credentialFlag(ctx, "SELECT CASE WHEN EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles owner ON owner.oid=d.datdba WHERE d.datname="+d+" AND owner.rolname='postgres') AND EXISTS(SELECT 1 FROM pg_authid r WHERE r.rolname="+t+" AND NOT r.rolsuper AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls AND r.rolpassword IS NULL AND NOT EXISTS(SELECT 1 FROM pg_auth_members m WHERE m.member=r.oid OR m.roleid=r.oid)) THEN 1 ELSE 0 END")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: unexpected PostgreSQL credential parent ownership", ErrOwnershipViolation)
	}
	return nil
}

// The manager must persist the claim and reject preexisting roles before calling
// EnsureCredential. The transactional marker additionally fences native retries.
func (e *NativeDatabaseEngine) credentialRoleState(ctx context.Context, role, database, tenant string) (bool, error) {
	r, d := databaseLiteral(role), databaseLiteral(database)
	marker := databaseLiteral(credentialRoleMarker(database, tenant))
	// A dbid of zero denotes a shared object. Only this database's CONNECT ACL
	// may be shared; ownership, parameter ACLs and dependencies elsewhere fail.
	sql := "SELECT COALESCE((SELECT CASE WHEN NOT r.rolsuper AND NOT r.rolinherit AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls AND r.rolconnlimit=-1 AND r.rolvaliduntil IS NULL" +
		" AND NOT EXISTS(SELECT 1 FROM pg_db_role_setting settings WHERE settings.setrole=r.oid)" +
		" AND shobj_description(r.oid,'pg_authid')=" + marker +
		" AND NOT EXISTS(SELECT 1 FROM pg_auth_members m WHERE m.member=r.oid OR m.roleid=r.oid)" +
		" AND NOT EXISTS(SELECT 1 FROM pg_shdepend s WHERE s.refclassid='pg_authid'::regclass AND s.refobjid=r.oid AND NOT (s.dbid<>0 AND s.dbid=COALESCE((SELECT oid FROM pg_database WHERE datname=" + d + "),0) OR s.dbid=0 AND s.classid='pg_database'::regclass AND s.objid=COALESCE((SELECT oid FROM pg_database WHERE datname=" + d + "),0) AND s.deptype='a'))" +
		" AND NOT EXISTS(SELECT 1 FROM pg_database d CROSS JOIN LATERAL aclexplode(d.datacl) a WHERE (a.grantee=r.oid OR a.grantor=r.oid) AND (d.datname<>" + d + " OR a.grantor=r.oid OR a.privilege_type<>'CONNECT' OR a.is_grantable))" +
		" AND NOT EXISTS(SELECT 1 FROM pg_database d WHERE d.datname<>" + d + " AND d.datallowconn AND has_database_privilege(r.oid,d.oid,'CONNECT'))" +
		" THEN COALESCE(r.rolpassword,'invalid') ELSE 'invalid' END FROM pg_authid r WHERE r.rolname=" + r + "),'missing')"
	out, err := e.credentialQuery(ctx, "postgres", sql)
	if err != nil {
		return false, err
	}
	if out == "missing" {
		return false, nil
	}
	// Compare format, not equality: an interrupted rotation may retain either
	// the previous verifier or the requested verifier.
	if ValidateDatabasePasswordHash(out) != nil {
		return false, fmt.Errorf("%w: unexpected PostgreSQL credential identity or grants", ErrOwnershipViolation)
	}
	return true, nil
}

func (e *NativeDatabaseEngine) lockCredential(ctx context.Context, role string) error {
	if err := e.credentialExec(ctx, "postgres", "ALTER ROLE "+pgIdentifier(role)+" NOLOGIN"); err != nil {
		return err
	}
	ok, err := e.credentialFlag(ctx, "SELECT CASE WHEN COALESCE(bool_and(pg_terminate_backend(pid)),true) THEN 1 ELSE 0 END FROM pg_stat_activity WHERE usename="+databaseLiteral(role)+" AND pid<>pg_backend_pid()")
	if err != nil {
		return err
	}
	if !ok {
		return errCredentialSQL
	}
	return nil
}

func (e *NativeDatabaseEngine) relockCredential(ctx context.Context, role string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	// Each statement autocommits. A failed termination never rolls NOLOGIN back.
	_ = e.lockCredential(ctx, role)
}

// LockCredential is the manager's barrier before peer-role or database changes.
func (e *NativeDatabaseEngine) LockCredential(ctx context.Context, role, database, tenant string) (err error) {
	if e.Engine == "mariadb" {
		return e.lockMariaCredential(ctx, role, database, tenant)
	}
	if e.Engine != "postgresql" {
		return fmt.Errorf("%w: password credentials require PostgreSQL", ErrInvalidInput)
	}
	if err = validateNativeCredentialNames(role, database, tenant); err != nil {
		return err
	}
	exists, err := e.credentialClaimedRole(ctx, role, database, tenant)
	if err != nil || !exists {
		return err
	}
	if err = e.lockCredential(ctx, role); err != nil {
		e.relockCredential(ctx, role)
	}
	return err
}

func (e *NativeDatabaseEngine) EnsureCredential(ctx context.Context, role, database, tenant, hash string, suspended bool) (err error) {
	if e.Engine == "mariadb" {
		return e.ensureMariaCredential(ctx, role, database, tenant, hash, suspended)
	}
	if e.Engine != "postgresql" {
		return fmt.Errorf("%w: password credentials require PostgreSQL", ErrInvalidInput)
	}
	if err = validateNativeCredentialNames(role, database, tenant); err != nil {
		return err
	}
	if err = ValidateDatabasePasswordHash(hash); err != nil {
		return fmt.Errorf("%w: invalid database password verifier", ErrInvalidInput)
	}
	exists, err := e.credentialClaimedRole(ctx, role, database, tenant)
	if err != nil {
		return err
	}
	if !exists {
		if err = e.verifyCredentialParents(ctx, database, tenant); err != nil {
			return err
		}
		// CREATE and COMMENT must commit together so an interrupted create cannot
		// leave an unmarked role that a retry would have to adopt.
		err = e.credentialExec(ctx, "postgres", "BEGIN; CREATE ROLE "+pgIdentifier(role)+" NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD "+databaseLiteral(hash)+"; COMMENT ON ROLE "+pgIdentifier(role)+" IS "+databaseLiteral(credentialRoleMarker(database, tenant))+"; COMMIT;")
		if err != nil {
			return err
		}
	}
	defer func() {
		if err != nil {
			e.relockCredential(ctx, role)
		}
	}()
	if err = e.lockCredential(ctx, role); err != nil {
		return err
	}
	if err = e.verifyCredentialParents(ctx, database, tenant); err != nil {
		return err
	}
	if exists, err = e.credentialRoleState(ctx, role, database, tenant); err != nil {
		return err
	} else if !exists {
		return fmt.Errorf("%w: PostgreSQL credential disappeared", ErrOwnershipViolation)
	}
	r, d, t := pgIdentifier(role), pgIdentifier(database), pgIdentifier(tenant)
	sql := "BEGIN; ALTER ROLE " + r + " PASSWORD " + databaseLiteral(hash) + "; " +
		"REVOKE ALL ON DATABASE " + d + " FROM " + r + "; GRANT CONNECT ON DATABASE " + d + " TO " + r + "; " +
		"GRANT USAGE,CREATE ON SCHEMA public TO " + r + "; " +
		"GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO " + r + "; GRANT ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public TO " + r + "; " +
		"ALTER DEFAULT PRIVILEGES FOR ROLE " + t + " IN SCHEMA public GRANT ALL PRIVILEGES ON TABLES TO " + r + "; " +
		"ALTER DEFAULT PRIVILEGES FOR ROLE " + t + " IN SCHEMA public GRANT ALL PRIVILEGES ON SEQUENCES TO " + r + "; " +
		"ALTER DEFAULT PRIVILEGES FOR ROLE " + r + " GRANT ALL PRIVILEGES ON TABLES TO " + t + "; " +
		"ALTER DEFAULT PRIVILEGES FOR ROLE " + r + " GRANT ALL PRIVILEGES ON SEQUENCES TO " + t + "; COMMIT;"
	if err = e.credentialExec(ctx, database, sql); err != nil {
		return err
	}
	if exists, err = e.credentialRoleState(ctx, role, database, tenant); err != nil {
		return err
	} else if !exists {
		return fmt.Errorf("%w: PostgreSQL credential disappeared", ErrOwnershipViolation)
	}
	if !suspended {
		err = e.credentialExec(ctx, "postgres", "ALTER ROLE "+r+" LOGIN")
	}
	return err
}

func (e *NativeDatabaseEngine) DropCredential(ctx context.Context, role, database, tenant string) (err error) {
	if e.Engine == "mariadb" {
		return e.dropMariaCredential(ctx, role, database, tenant)
	}
	if e.Engine != "postgresql" {
		return fmt.Errorf("%w: password credentials require PostgreSQL", ErrInvalidInput)
	}
	if err = validateNativeCredentialNames(role, database, tenant); err != nil {
		return err
	}
	exists, err := e.credentialClaimedRole(ctx, role, database, tenant)
	if err != nil || !exists {
		return err
	}
	defer func() {
		if err != nil {
			e.relockCredential(ctx, role)
		}
	}()
	if err = e.lockCredential(ctx, role); err != nil {
		return err
	}
	if exists, err = e.credentialRoleState(ctx, role, database, tenant); err != nil {
		return err
	} else if !exists {
		return nil
	}
	dbExists, err := e.credentialDatabaseExists(ctx, database)
	if err != nil {
		return err
	}
	if dbExists {
		if err = e.verifyCredentialParents(ctx, database, tenant); err != nil {
			return err
		}
		if err = e.credentialExec(ctx, database, "BEGIN; REASSIGN OWNED BY "+pgIdentifier(role)+" TO "+pgIdentifier(tenant)+"; DROP OWNED BY "+pgIdentifier(role)+"; COMMIT;"); err != nil {
			return err
		}
	}
	// Recheck shared/local dependencies after cleanup, including the case where
	// the parent database disappeared during a previous removal attempt.
	if exists, err = e.credentialRoleState(ctx, role, database, tenant); err != nil {
		return err
	} else if !exists {
		return nil
	}
	return e.credentialExec(ctx, "postgres", "DROP ROLE "+pgIdentifier(role))
}
