//go:build !linux

package node

import "context"

type nativeCredentialSQLRunner struct{}

func (nativeCredentialSQLRunner) RunSQL(context.Context, string, string) (string, error) {
	return "", ErrUnsupportedOS
}
