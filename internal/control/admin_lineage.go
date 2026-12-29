package control

import (
	"context"
	"database/sql"
)

type adminLineageReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func adminLineageValid(ctx context.Context, reader adminLineageReader, identity sql.NullString, revision sql.NullInt64, source sql.NullString) (bool, error) {
	if !identity.Valid && !revision.Valid {
		return true, nil
	}
	if !identity.Valid || !revision.Valid || revision.Int64 < 1 || !source.Valid {
		return false, nil
	}
	var valid bool
	err := reader.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM admin_users WHERE id=$1 AND source_key_id=$2 AND enabled AND revision=$3)`, identity.String, source.String, revision.Int64).Scan(&valid)
	return valid, err
}

func adminLineageValues(p principal) (any, any) {
	if p.AdminUserID == "" {
		return nil, nil
	}
	return p.AdminUserID, p.AdminRevision
}
