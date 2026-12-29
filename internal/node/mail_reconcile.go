package node

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
)

func rejectUnmanagedMailState(username string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	st, err := NewMailManager(MailManagerConfig{}).readState(username)
	if err != nil {
		return err
	}
	if st != nil {
		return fmt.Errorf("mail manager unavailable")
	}
	return nil
}

func (r *Reconciler) prepareMail(ctx context.Context, req ApplyAccountRequest) error {
	if err := ValidateUsername(req.Username); err != nil {
		return err
	}
	claim, err := deletionClaimPath(r.cfg.ManagedRoot, req.Username)
	if err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(claim); err != nil {
		return err
	} else if exists {
		return ErrOwnershipViolation
	}
	account, err := ManagedAccountDir(r.cfg.ManagedRoot, req.Username)
	if err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(account); err != nil {
		return err
	} else if exists {
		if _, err := ReadAndVerifyOwnershipMarker(account, req.Username); err != nil {
			return err
		}
		if err := r.cfg.Backend.VerifyOwnershipSecurity(account, filepath.Join(account, OwnershipMarkerFile)); err != nil {
			return err
		}
	}
	return r.cfg.Mail.Prepare(ctx, req.Username, req.Mail)
}
