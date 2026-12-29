//go:build !linux

package node

import "errors"

func secureDNSPath(string, bool) error { return errors.New("native DNS manager requires Linux root") }
func lockDNS(string) (func(), error) {
	return nil, errors.New("native DNS manager requires Linux root")
}
