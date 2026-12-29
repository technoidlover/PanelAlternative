package node

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// RenderSystemdSlice generates a cgroups v2 systemd slice unit for a validated account.
func RenderSystemdSlice(req ApplyAccountRequest) (string, error) {
	if err := ValidateApplyRequest(&req); err != nil {
		return "", err
	}
	return fmt.Sprintf(`# Managed by hosting-native for account %s. Do not edit manually.
[Unit]
Description=Hosting Native account slice for %s

[Slice]
CPUAccounting=yes
CPUQuota=%d%%
MemoryAccounting=yes
MemoryMax=%d
TasksAccounting=yes
TasksMax=%d
`, req.Username, req.Username, req.CPUPercent, req.MemoryBytes, req.TasksMax), nil
}

// SystemdManager reconciles platform-owned systemd slice units.
type SystemdManager struct {
	Dir    string
	Runner CommandRunner
}

// ApplySlice writes the account's systemd slice unit, reloads systemd, and starts or stops it.
func (m *SystemdManager) ApplySlice(ctx context.Context, req ApplyAccountRequest) error {
	slicePath, err := SystemdSlicePath(m.Dir, req.Username)
	if err != nil {
		return err
	}
	rendered, err := RenderSystemdSlice(req)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return fmt.Errorf("create systemd slice directory: %w", err)
	}

	priorData, priorMode, existed, err := SnapshotFile(slicePath)
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(slicePath, []byte(rendered), 0o644); err != nil {
		return fmt.Errorf("write systemd slice: %w", err)
	}

	applyErr := m.reloadAndSetState(ctx, SystemdSliceName(req.Username), req.Suspended)
	if applyErr != nil {
		if restoreErr := RestoreFile(slicePath, priorData, priorMode, existed); restoreErr != nil {
			return fmt.Errorf("%w (additionally failed to restore prior systemd slice: %v)", applyErr, restoreErr)
		}
		_, _, _ = m.Runner.Run(ctx, "systemctl", "daemon-reload")
		return applyErr
	}
	return nil
}

// RemoveSlice stops the account's systemd slice if present, deletes the unit file, and reloads systemd.
func (m *SystemdManager) RemoveSlice(ctx context.Context, username string) error {
	slicePath, err := SystemdSlicePath(m.Dir, username)
	if err != nil {
		return err
	}

	priorData, priorMode, existed, err := SnapshotFile(slicePath)
	if err != nil {
		return err
	}
	if !existed {
		if out, code, e := m.Runner.Run(ctx, "systemctl", "stop", SystemdSliceName(username)); e != nil && code != 5 {
			return fmt.Errorf("stop absent slice: %s", sanitizeCommandOutput(out, e))
		}
		if out, _, e := m.Runner.Run(ctx, "systemctl", "daemon-reload"); e != nil {
			return fmt.Errorf("reload absent slice: %s", sanitizeCommandOutput(out, e))
		}
		return nil
	}

	sliceName := SystemdSliceName(username)
	if out, exitCode, err := m.Runner.Run(ctx, "systemctl", "stop", sliceName); err != nil && exitCode != 5 {
		return fmt.Errorf("stop systemd slice failed: %s", sanitizeCommandOutput(out, err))
	}

	if err := os.Remove(slicePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove systemd slice: %w", err)
	}

	if out, _, err := m.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		if restoreErr := RestoreFile(slicePath, priorData, priorMode, true); restoreErr != nil {
			return fmt.Errorf("systemd daemon-reload failed: %s (restore failed: %v)", sanitizeCommandOutput(out, err), restoreErr)
		}
		return fmt.Errorf("systemd daemon-reload failed: %s", sanitizeCommandOutput(out, err))
	}
	return nil
}

func (m *SystemdManager) reloadAndSetState(ctx context.Context, sliceName string, suspended bool) error {
	if out, _, err := m.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload failed: %s", sanitizeCommandOutput(out, err))
	}
	if suspended {
		if out, exitCode, err := m.Runner.Run(ctx, "systemctl", "stop", sliceName); err != nil && exitCode != 5 {
			return fmt.Errorf("systemd stop slice failed: %s", sanitizeCommandOutput(out, err))
		}
		return nil
	}
	if out, _, err := m.Runner.Run(ctx, "systemctl", "start", sliceName); err != nil {
		return fmt.Errorf("systemd start slice failed: %s", sanitizeCommandOutput(out, err))
	}
	return nil
}
