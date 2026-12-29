//go:build !linux

package node

import "context"

type unsupportedQuotaManager struct{}

func NewQuotaManager(string) QuotaManager                   { return unsupportedQuotaManager{} }
func (unsupportedQuotaManager) Probe(context.Context) error { return ErrQuotaUnavailable }
func (unsupportedQuotaManager) Claim(context.Context, string, string, uint32, uint32) error {
	return ErrQuotaUnavailable
}
func (unsupportedQuotaManager) Apply(context.Context, string, string, int64, int64) (QuotaStatus, error) {
	return QuotaStatus{}, ErrQuotaUnavailable
}
func (unsupportedQuotaManager) Status(context.Context, string, string) (QuotaStatus, error) {
	return QuotaStatus{}, ErrQuotaUnavailable
}
func (unsupportedQuotaManager) Clear(context.Context, string, string, *OwnershipMarker) error {
	return ErrQuotaUnavailable
}
