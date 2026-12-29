//go:build !linux

package node

import "context"

type nativeMariaCredentialSQLRunner struct{}

func (nativeMariaCredentialSQLRunner) RunMariaSQL(context.Context, string) (string, error) {
	return "", errMariaCredentialSQL
}
