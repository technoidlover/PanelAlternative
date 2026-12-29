package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// ReconcilerConfig configures paths and OS dependencies for account reconciliation.
type ReconcilerConfig struct {
	ManagedRoot       string
	NginxDir          string
	SystemdDir        string
	RuntimeConfigRoot string
	RuntimeRunRoot    string
	PHPFPMBinary      string
	NodeBinary        string
	Backend           AccountBackend
	Runner            CommandRunner
	Now               func() time.Time
	DatabaseBackups   *DatabaseBackupManager
	Databases         *DatabaseManager
	Files             FileExecutor
	Quota             QuotaManager
	SFTP              SFTPExecutor
	Mail              MailExecutor
}

// Reconciler serializes and executes platform-owned account apply/delete operations.
type Reconciler struct {
	cfg     ReconcilerConfig
	nginx   *NginxManager
	systemd *SystemdManager
	runtime *RuntimeManager
	lockCh  chan struct{}
}

// NewReconciler constructs a validated Reconciler with default paths/backends where omitted.
func NewReconciler(cfg ReconcilerConfig) (*Reconciler, error) {
	if cfg.ManagedRoot == "" {
		cfg.ManagedRoot = DefaultManagedRoot
	}
	if cfg.NginxDir == "" {
		cfg.NginxDir = DefaultNginxDir
	}
	if cfg.SystemdDir == "" {
		cfg.SystemdDir = DefaultSystemdDir
	}
	if cfg.RuntimeConfigRoot == "" {
		if runtime.GOOS == "linux" {
			cfg.RuntimeConfigRoot = DefaultRuntimeConfigRoot
		} else {
			cfg.RuntimeConfigRoot = filepath.Join(filepath.Dir(filepath.Clean(cfg.ManagedRoot)), "runtime-config")
		}
	}
	if cfg.RuntimeRunRoot == "" {
		if runtime.GOOS == "linux" {
			cfg.RuntimeRunRoot = DefaultRuntimeRunRoot
		} else {
			cfg.RuntimeRunRoot = filepath.Join(filepath.Dir(filepath.Clean(cfg.ManagedRoot)), "runtime-run")
		}
	}
	if cfg.PHPFPMBinary == "" {
		cfg.PHPFPMBinary = DefaultPHPFPMBinary
	}
	if cfg.NodeBinary == "" {
		cfg.NodeBinary = DefaultNodeBinary
	}
	for name, p := range map[string]string{
		"managed root":        cfg.ManagedRoot,
		"nginx dir":           cfg.NginxDir,
		"systemd dir":         cfg.SystemdDir,
		"runtime config root": cfg.RuntimeConfigRoot,
		"runtime run root":    cfg.RuntimeRunRoot,
	} {
		if !isAbsPath(p) {
			return nil, fmt.Errorf("%w: %s must be an absolute path", ErrInvalidInput, name)
		}
	}
	if cfg.Runner == nil {
		cfg.Runner = ExecCommandRunner{}
	}
	if cfg.Backend == nil {
		cfg.Backend = LinuxAccountBackend{Runner: cfg.Runner, Quota: cfg.Quota}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	return &Reconciler{
		cfg:     cfg,
		nginx:   &NginxManager{Dir: filepath.Clean(cfg.NginxDir), Runner: cfg.Runner},
		systemd: &SystemdManager{Dir: filepath.Clean(cfg.SystemdDir), Runner: cfg.Runner},
		runtime: &RuntimeManager{
			SystemdDir:        filepath.Clean(cfg.SystemdDir),
			RuntimeConfigRoot: filepath.Clean(cfg.RuntimeConfigRoot),
			RuntimeRunRoot:    filepath.Clean(cfg.RuntimeRunRoot),
			PHPFPMBinary:      cfg.PHPFPMBinary,
			NodeBinary:        cfg.NodeBinary,
			Runner:            cfg.Runner,
			Backend:           cfg.Backend,
		},
		lockCh: make(chan struct{}, 1),
	}, nil
}

// Runtimes returns the live catalog of supported runtimes and whether fixed binaries are installed.
func (r *Reconciler) Runtimes() RuntimesResponse {
	return RuntimesResponse{
		Data: r.cfg.Backend.ProbeRuntimes(r.cfg.PHPFPMBinary, r.cfg.NodeBinary),
	}
}

// Apply performs PUT-style reconciliation for a static, PHP 8.3, or Node 24 hosting account.
func (r *Reconciler) Apply(ctx context.Context, req ApplyAccountRequest) error {
	_, err := r.ApplyWithQuota(ctx, req)
	return err
}

func (r *Reconciler) ApplyWithQuota(ctx context.Context, req ApplyAccountRequest) (*bool, error) {
	var overLimit *bool
	err := r.apply(ctx, req, &overLimit)
	return overLimit, err
}

func (r *Reconciler) apply(ctx context.Context, req ApplyAccountRequest, overLimit **bool) error {
	if req.Mail != nil && r.cfg.Mail == nil {
		return fmt.Errorf("mail manager unavailable")
	}
	release, err := r.acquireLock(ctx)
	if err != nil {
		return err
	}
	defer release()
	if r.cfg.DatabaseBackups != nil {
		if err := r.cfg.DatabaseBackups.CheckApply(req.Username, req.AccountID, req.Generation, req.Databases); err != nil {
			return err
		}
	}
	if r.cfg.Databases != nil {
		if err := r.cfg.Databases.checkIdentity(ctx, req.Username, req.Databases, req.AccountID, req.Generation); err != nil {
			return err
		}
	}
	if r.cfg.Mail != nil {
		if err := r.prepareMail(ctx, req); err != nil {
			return err
		}
	} else if err := rejectUnmanagedMailState(req.Username); err != nil {
		return err
	}
	if err := ValidateApplyRequest(&req); err != nil {
		if req.Suspended && r.cfg.SFTP != nil && ValidateUsername(req.Username) == nil && ValidateSFTPConfig(req.SFTP) == nil {
			account := filepath.Join(r.cfg.ManagedRoot, req.Username)
			if _, ownedErr := ReadAndVerifyOwnershipMarker(account, req.Username); ownedErr == nil && r.cfg.Backend.VerifyOwnershipSecurity(account, filepath.Join(account, OwnershipMarkerFile)) == nil {
				return errors.Join(err, r.cfg.SFTP.Stop(ctx, req.Username))
			}
		}
		return err
	}
	if req.SFTP != nil && req.SFTP.Enabled && r.cfg.SFTP == nil {
		return fmt.Errorf("SFTP manager unavailable")
	}
	if r.cfg.Quota == nil && !req.Suspended && (req.DiskBytes != 0 || req.Inodes != 0) {
		return ErrQuotaUnavailable
	}
	if r.cfg.Quota != nil {
		if err := validateApplyQuotaLimits(&req, false); err != nil {
			return err
		}
	}
	if !req.Suspended && len(req.Databases) > 0 && r.cfg.Databases == nil {
		return fmt.Errorf("database manager unavailable")
	}
	if err := r.cfg.Backend.EnsureSupportedOS(); err != nil {
		return err
	}

	if !req.Suspended && r.cfg.Quota == nil {
		// Active provisioning requires a working runtime before account side effects.
		if err := r.cfg.Backend.CheckRuntimeInstalled(req.Runtime, r.cfg.PHPFPMBinary, r.cfg.NodeBinary); err != nil {
			return err
		}
	}

	managedRoot := filepath.Clean(r.cfg.ManagedRoot)
	claimPath, err := deletionClaimPath(managedRoot, req.Username)
	if err != nil {
		return err
	}
	if _, exists, e := EnsureNoSymlink(claimPath); e != nil {
		return e
	} else if exists {
		return fmt.Errorf("%w: account deletion is pending", ErrOwnershipViolation)
	}
	accountDir, err := ManagedAccountDir(managedRoot, req.Username)
	if err != nil {
		return err
	}
	markerPath := filepath.Join(accountDir, OwnershipMarkerFile)
	publicHTMLDir := filepath.Join(accountDir, "public_html")
	linuxUser := LinuxUsername(req.Username)
	if r.cfg.Quota != nil {
		if err := r.cfg.Quota.Probe(ctx); err != nil {
			// Do not create accounts on a missing/incorrect volume. An existing
			// verified account still needs its local suspension barriers applied.
			if _, e := ReadAndVerifyOwnershipMarker(accountDir, req.Username); e != nil {
				return ErrQuotaUnavailable
			}
		}
	}

	dirInfo, dirExists, err := EnsureNoSymlink(accountDir)
	if err != nil {
		return err
	}
	var existingMarker *OwnershipMarker
	if dirExists {
		if !dirInfo.IsDir() {
			return fmt.Errorf("%w: account path exists and is not a directory", ErrOwnershipViolation)
		}
		existingMarker, err = ReadAndVerifyOwnershipMarker(accountDir, req.Username)
		if err != nil {
			return err
		}
		if err := r.cfg.Backend.VerifyOwnershipSecurity(accountDir, markerPath); err != nil {
			return err
		}
	} else {
		// Refuse pre-existing hp_<username> Linux accounts when no ownership marker exists,
		// even if their home directory matches accountDir.
		userExists, err := r.cfg.Backend.UserExists(ctx, linuxUser)
		if err != nil {
			return err
		}
		if userExists {
			return fmt.Errorf("%w: ownership marker missing for existing linux account", ErrOwnershipViolation)
		}

	}
	if r.cfg.Databases != nil {
		if err := r.cfg.Databases.PrepareIdentity(ctx, req.Username, req.Databases, req.AccountID, req.Generation); err != nil {
			return err
		}
	}
	if !dirExists {
		// Establish a root-owned validated ownership claim before useradd or any
		// other side effects so interrupted first-time provisioning can safely resume
		// or be deleted on retry.
		if err := os.MkdirAll(managedRoot, 0o711); err != nil {
			return fmt.Errorf("create managed root: %w", err)
		}
		if err := os.Mkdir(accountDir, 0o751); err != nil {
			return fmt.Errorf("%w: create account directory: %v", ErrOwnershipViolation, err)
		}
		if err := WriteOwnershipMarkerAtomic(accountDir, req.Username, req.Hostname, r.cfg.Now(), nil); err != nil {
			_ = os.Remove(accountDir)
			return err
		}
		if err := r.cfg.Backend.LockdownMarker(accountDir, markerPath); err != nil {
			_ = os.RemoveAll(accountDir)
			return err
		}
	}

	if existingMarker != nil && r.cfg.SFTP != nil {
		if err := r.cfg.SFTP.Stop(ctx, req.Username); err != nil {
			if req.Suspended {
				return errors.Join(err, r.suspendAccount(ctx, req))
			}
			return err
		}
	}
	if err := r.cfg.Backend.EnsureAccount(
		ctx,
		managedRoot,
		req.Username,
		linuxUser,
		accountDir,
		publicHTMLDir,
		req.Suspended,
	); err != nil {
		if req.Suspended || r.cfg.Quota != nil {
			return errors.Join(err, r.suspendAccount(ctx, req))
		}
		return err
	}
	var quotaErr error
	if r.cfg.Quota == nil && (req.DiskBytes != 0 || req.Inodes != 0) {
		quotaErr = ErrQuotaUnavailable
	}
	if r.cfg.Quota != nil {
		status, err := r.cfg.Quota.Apply(ctx, req.Username, accountDir, req.DiskBytes, req.Inodes)
		if err != nil {
			quotaErr = err
			req.Suspended = true
		} else {
			value := status.OverLimit
			*overLimit = &value
			req.Suspended = req.Suspended || value
		}
		if req.Suspended {
			// Ensure the OS identity is expired as well when quota added the lock.
			if err := r.cfg.Backend.EnsureAccount(ctx, managedRoot, req.Username, linuxUser, accountDir, publicHTMLDir, true); err != nil {
				quotaErr = errors.Join(quotaErr, err)
			}
		}
		if existingMarker != nil {
			existingMarker, err = ReadAndVerifyOwnershipMarker(accountDir, req.Username)
			if err != nil {
				return errors.Join(err, r.suspendAccount(ctx, req))
			}
		}
	}

	if r.cfg.Mail != nil && req.Mail != nil {
		if err := r.cfg.Mail.PrepareStorage(ctx, req.Username, req.Mail); err != nil {
			if req.Suspended {
				return errors.Join(quotaErr, err, r.suspendAccount(ctx, req))
			}
			return err
		}
	}
	if req.Suspended {
		if r.cfg.Mail != nil {
			if err := r.cfg.Mail.Apply(ctx, req.Username, req.Mail, true); err != nil {
				return errors.Join(quotaErr, err, r.suspendAccount(ctx, req))
			}
		}
		return errors.Join(quotaErr, r.suspendAccount(ctx, req))
	}
	if r.cfg.Quota != nil {
		if err := r.cfg.Backend.CheckRuntimeInstalled(req.Runtime, r.cfg.PHPFPMBinary, r.cfg.NodeBinary); err != nil {
			return err
		}
	}

	if err := r.cfg.Backend.EnsureRuntimeContent(ctx, req.Username, linuxUser, accountDir, req.Runtime, req.Entrypoint); err != nil {
		return err
	}

	if req.Runtime == RuntimePHP {
		if err := r.cfg.Backend.EnsurePHPSocketAccess(ctx, req.Username, linuxUser, filepath.Clean(r.cfg.RuntimeRunRoot)); err != nil {
			return err
		}
	}

	if existingMarker != nil {
		if err := WriteOwnershipMarkerAtomic(accountDir, req.Username, req.Hostname, r.cfg.Now(), existingMarker); err != nil {
			return err
		}
		if err := r.cfg.Backend.LockdownMarker(accountDir, markerPath); err != nil {
			return err
		}
	}

	if r.cfg.Databases != nil {
		if err := r.cfg.Databases.ApplyIdentity(ctx, req.Username, req.Databases, req.Suspended, req.AccountID, req.Generation); err != nil {
			return err
		}
	}

	if err := r.systemd.ApplySlice(ctx, req); err != nil {
		return err
	}
	if r.cfg.SFTP != nil {
		if err := r.cfg.SFTP.Apply(ctx, req.Username, req.SFTP); err != nil {
			return err
		}
	}

	if req.Runtime == RuntimeStatic {
		if err := r.runtime.RemoveAppService(ctx, req.Username); err != nil {
			return err
		}
	} else {
		if err := r.runtime.ApplyAppService(ctx, AppServiceSpec{
			MailIsolation:     req.Mail != nil,
			Username:          req.Username,
			Runtime:           req.Runtime,
			Suspended:         req.Suspended,
			AccountDir:        accountDir,
			ManagedRoot:       managedRoot,
			RuntimeConfigRoot: filepath.Clean(r.cfg.RuntimeConfigRoot),
			RuntimeRunRoot:    filepath.Clean(r.cfg.RuntimeRunRoot),
			PHPFPMBinary:      r.cfg.PHPFPMBinary,
			NodeBinary:        r.cfg.NodeBinary,
			NodePort:          req.NodePort,
			Entrypoint:        req.Entrypoint,
		}); err != nil {
			return err
		}
	}

	var phpSocketPath string
	if req.Runtime == RuntimePHP {
		phpSocketPath, err = PHPSocketPath(r.cfg.RuntimeRunRoot, req.Username)
		if err != nil {
			return err
		}
	}

	if err := r.nginx.ApplyRuntimeVhost(ctx, NginxVhostSpec{
		Username:      req.Username,
		Hostname:      req.Hostname,
		Aliases:       req.Aliases,
		PublicHTMLDir: publicHTMLDir,
		Suspended:     req.Suspended,
		Runtime:       req.Runtime,
		PHPSocketPath: phpSocketPath,
		NodePort:      req.NodePort,
	}); err != nil {
		return err
	}

	if r.cfg.Mail != nil {
		return r.cfg.Mail.Apply(ctx, req.Username, req.Mail, false)
	}
	return nil
}

// Delete idempotently removes a platform-owned hosting account after verifying ownership.
func (r *Reconciler) Delete(ctx context.Context, req DeleteAccountRequest) error {
	if err := ValidateDeleteRequest(&req); err != nil {
		return err
	}
	release, err := r.acquireLock(ctx)
	if err != nil {
		return err
	}
	defer release()
	if r.cfg.DatabaseBackups != nil {
		if err := r.cfg.DatabaseBackups.PrepareDelete(req.Username, req.AccountID, req.Generation); err != nil {
			return err
		}
	}
	if r.cfg.Mail != nil {
		if err := r.cfg.Mail.CheckDelete(req.Username, req.AccountID, req.Generation); err != nil {
			return err
		}

	} else if err := rejectUnmanagedMailState(req.Username); err != nil {
		return err
	}

	if r.cfg.Databases != nil {
		if err := r.cfg.Databases.PrepareRemoval(req.Username, req.AccountID, req.Generation); err != nil {
			return err
		}
	}

	if err := r.cfg.Backend.EnsureSupportedOS(); err != nil {
		return err
	}

	accountDir, err := ManagedAccountDir(r.cfg.ManagedRoot, req.Username)
	if err != nil {
		return err
	}
	markerPath := filepath.Join(accountDir, OwnershipMarkerFile)
	linuxUser := LinuxUsername(req.Username)

	_, dirExists, err := EnsureNoSymlink(accountDir)
	if err != nil {
		return err
	}
	claimPath, err := deletionClaimPath(r.cfg.ManagedRoot, req.Username)
	if err != nil {
		return err
	}
	_, hasClaim, err := EnsureNoSymlink(claimPath)
	if err != nil {
		return err
	}
	if hasClaim {
		if err := r.cfg.Backend.VerifyOwnershipSecurity(r.cfg.ManagedRoot, claimPath); err != nil {
			return err
		}
		if _, err := readOwnershipRecord(claimPath, accountDir, req.Username); err != nil {
			return err
		}
		if dirExists {
			if err := r.cfg.Backend.VerifyOwnershipSecurity(accountDir, claimPath); err != nil {
				return err
			}
		}
		if r.cfg.Mail != nil {
			if err := r.cfg.Mail.PrepareDelete(ctx, req.Username, req.AccountID, req.Generation); err != nil {
				return err
			}
		}
	} else if dirExists {
		if _, err := ReadAndVerifyOwnershipMarker(accountDir, req.Username); err != nil {
			return err
		}
		if err := r.cfg.Backend.VerifyOwnershipSecurity(accountDir, markerPath); err != nil {
			return err
		}
		if r.cfg.Mail != nil {
			if err := r.cfg.Mail.PrepareDelete(ctx, req.Username, req.AccountID, req.Generation); err != nil {
				return err
			}
		}
		record, err := os.ReadFile(markerPath)
		if err != nil {
			return err
		}
		if err := WriteFileAtomic(claimPath, record, 0o600); err != nil {
			return err
		}
		if err := r.cfg.Backend.LockdownMarker(r.cfg.ManagedRoot, claimPath); err != nil {
			return err
		}
		hasClaim = true
	} else {
		userExists, err := r.cfg.Backend.UserExists(ctx, linuxUser)
		if err != nil {
			return err
		}
		if userExists {
			return fmt.Errorf("%w: ownership marker missing for existing linux account", ErrOwnershipViolation)
		}
		if r.cfg.Mail != nil {
			if err := r.cfg.Mail.PrepareDelete(ctx, req.Username, req.AccountID, req.Generation); err != nil {
				return err
			}
		}
	}

	if fileBackupAccountID.MatchString(req.AccountID) {
		if err := purgeFileBackupArchives(req.AccountID, req.Username); err != nil {
			return err
		}
	}
	if r.cfg.DatabaseBackups != nil {
		if !hasClaim {
			l, e := r.cfg.DatabaseBackups.load(req.Username)
			if e != nil {
				return e
			}
			if len(l.Records) > 0 {
				return ErrOwnershipViolation
			}
		}
		if err := r.cfg.DatabaseBackups.Cleanup(req.Username, req.AccountID, req.Generation); err != nil {
			return err
		}
	}

	if r.cfg.Mail != nil {
		if err := r.cfg.Mail.Remove(ctx, req.Username, req.AccountID, req.Generation); err != nil {
			return err
		}
	}
	if r.cfg.SFTP != nil {
		if err := r.cfg.SFTP.Remove(ctx, req.Username); err != nil {
			return err
		}
	}
	if err := r.nginx.RemoveVhost(ctx, req.Username); err != nil {
		return err
	}
	if err := r.runtime.RemoveAppService(ctx, req.Username); err != nil {
		return err
	}
	if err := r.systemd.RemoveSlice(ctx, req.Username); err != nil {
		return err
	}
	if r.cfg.Databases != nil {
		if !hasClaim {
			exists, err := r.cfg.Databases.HasManifest(req.Username)
			if err != nil {
				return err
			}
			if exists {
				return fmt.Errorf("%w: database deletion requires account ownership claim", ErrOwnershipViolation)
			}
		}
		if err := r.cfg.Databases.RemoveAllIdentity(ctx, req.Username, req.AccountID, req.Generation); err != nil {
			return err
		}
	}
	var quotaRecord *OwnershipMarker
	if r.cfg.Quota != nil && hasClaim {
		quotaRecord, err = readOwnershipRecord(claimPath, accountDir, req.Username)
		if err != nil {
			return err
		}
	}
	if err := SafeRemoveManagedAccountDir(r.cfg.ManagedRoot, req.Username); err != nil {
		return err
	}
	if r.cfg.Quota != nil {
		if err := r.cfg.Quota.Clear(ctx, req.Username, accountDir, quotaRecord); err != nil {
			return err
		}
	}
	if err := r.cfg.Backend.DeleteUser(ctx, linuxUser, accountDir); err != nil {
		return err
	}
	if hasClaim {
		if err := os.Remove(claimPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := syncDirectory(r.cfg.ManagedRoot); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) acquireLock(ctx context.Context) (func(), error) {
	select {
	case r.lockCh <- struct{}{}:
		return func() { <-r.lockCh }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %v", ErrBusyTimeout, ctx.Err())
	}
}

func (r *Reconciler) suspendAccount(ctx context.Context, req ApplyAccountRequest) error {
	req.Suspended = true
	var sftpErr error
	if r.cfg.SFTP != nil {
		sftpErr = r.cfg.SFTP.Stop(ctx, req.Username)
	}
	appErr := r.runtime.SuspendAppService(ctx, req.Username)
	webErr := r.nginx.ApplyRuntimeVhost(ctx, NginxVhostSpec{Username: req.Username, Hostname: req.Hostname, Aliases: req.Aliases, Suspended: true, Runtime: req.Runtime})
	sliceErr := r.systemd.ApplySlice(ctx, req)
	var dbErr error
	if r.cfg.Databases != nil {
		dbErr = r.cfg.Databases.ApplyIdentity(ctx, req.Username, req.Databases, true, req.AccountID, req.Generation)
	} else if len(req.Databases) > 0 {
		dbErr = fmt.Errorf("database manager unavailable")
	}
	return errors.Join(sftpErr, appErr, webErr, sliceErr, dbErr)
}
