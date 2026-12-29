//go:build !linux

package control

import "context"

func collectAdminDiagnostics(context.Context, string) (any, error) {
	return nil, errDiagnosticsUnsupported
}
