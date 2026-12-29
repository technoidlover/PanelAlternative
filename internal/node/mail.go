package node

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	DefaultMailConfigRoot  = "/etc/hosting-native-mail"
	DefaultMailRunRoot     = "/run/hosting-native-mail"
	DefaultMailAgentBinary = "/opt/hosting-native/bin/hosting-agent"
	MinMailPort            = 40000
	MaxMailPort            = 49999
	MaxMailboxes           = 20
	MaxMailboxHistory      = 40
)

type MailConfig struct {
	AccountID  string        `json:"account_id"`
	Generation int64         `json:"generation"`
	Port       int           `json:"port"`
	Mailboxes  []MailboxSpec `json:"mailboxes"`
	Suspended  bool          `json:"suspended"`
}

type MailboxSpec struct {
	ID             string     `json:"id"`
	Address        string     `json:"address"`
	PasswordHash   string     `json:"password_hash"`
	State          string     `json:"state"`
	ProofVerified  bool       `json:"proof_verified"`
	ProofExpiresAt *time.Time `json:"proof_expires_at"`
	DomainPresent  bool       `json:"domain_present"`
}

type MailStatus struct {
	Available bool `json:"available"`
	Running   bool `json:"running"`
	Port      int  `json:"port"`
}

type MailExecutor interface {
	Prepare(context.Context, string, *MailConfig) error
	PrepareStorage(context.Context, string, *MailConfig) error
	Apply(context.Context, string, *MailConfig, bool) error
	CheckDelete(string, string, int64) error
	PrepareDelete(context.Context, string, string, int64) error
	Remove(context.Context, string, string, int64) error
	Status(context.Context, string) (MailStatus, error)
}

type MailManagerConfig struct {
	Quota                                        QuotaManager
	ManagedRoot, ConfigRoot, RunRoot, SystemdDir string
	Runner                                       CommandRunner
	Now                                          func() time.Time
}

type MailManager struct {
	cfg      MailManagerConfig
	identity func(string, *OwnershipMarker) (uint32, uint32, error)
}

func NewMailManager(cfg MailManagerConfig) *MailManager {
	if cfg.ManagedRoot == "" {
		cfg.ManagedRoot = DefaultManagedRoot
	}
	if cfg.ConfigRoot == "" {
		cfg.ConfigRoot = DefaultMailConfigRoot
	}
	if cfg.RunRoot == "" {
		cfg.RunRoot = DefaultMailRunRoot
	}
	if cfg.SystemdDir == "" {
		cfg.SystemdDir = DefaultSystemdDir
	}
	if cfg.Runner == nil {
		cfg.Runner = ExecCommandRunner{}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Quota == nil {
		cfg.Quota = NewQuotaManager(cfg.ManagedRoot)
	}
	return &MailManager{cfg: cfg, identity: mailIdentity}
}

var mailAccountPattern = regexp.MustCompile(`^host_[0-9a-f]{24}$`)
var mailboxIDPattern = regexp.MustCompile(`^mbx_[0-9a-f]{24}$`)
var mailLocalPattern = regexp.MustCompile("^[a-z0-9!#$%&'*+/=?^_`{|}~.-]+$")

func ValidateMailConfig(cfg *MailConfig) error {
	if cfg == nil {
		return nil
	}
	if !mailAccountPattern.MatchString(cfg.AccountID) || cfg.Generation <= 0 || cfg.Port < MinMailPort || cfg.Port > MaxMailPort || len(cfg.Mailboxes) > MaxMailboxHistory {
		return fmt.Errorf("%w: invalid mail header or limits", ErrInvalidInput)
	}
	ids, addresses := map[string]bool{}, map[string]bool{}
	present := 0
	for _, mb := range cfg.Mailboxes {
		parts := strings.Split(mb.Address, "@")
		validAddress := len(parts) == 2 && len(mb.Address) <= 254 && len(parts[0]) <= 64 && mailLocalPattern.MatchString(parts[0]) && !strings.HasPrefix(parts[0], ".") && !strings.HasSuffix(parts[0], ".") && !strings.Contains(parts[0], "..")
		if validAddress {
			host, err := NormalizeAndValidateHostname(parts[1])
			validAddress = err == nil && host == parts[1]
		}
		if !mailboxIDPattern.MatchString(mb.ID) || !validAddress || ids[mb.ID] || addresses[mb.Address] || (mb.State != "present" && mb.State != "absent") {
			return fmt.Errorf("%w: invalid or duplicate mailbox", ErrInvalidInput)
		}
		ids[mb.ID], addresses[mb.Address] = true, true
		if mb.State == "present" {
			present++
		}
		if (mb.State == "present" || mb.PasswordHash != "") && !validMailHash(mb.PasswordHash) {
			return fmt.Errorf("%w: invalid mailbox password hash", ErrInvalidInput)
		}
	}
	if present > MaxMailboxes {
		return fmt.Errorf("%w: too many present mailboxes", ErrInvalidInput)
	}
	return nil
}

func validMailHash(hash string) bool {
	const prefix = "{ARGON2ID}$argon2id$v=19$m=65536,t=3,p=1$"
	if !strings.HasPrefix(hash, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(hash, prefix), "$")
	if len(parts) != 2 {
		return false
	}
	for i, size := range []int{16, 32} {
		raw, err := base64.RawStdEncoding.Strict().DecodeString(parts[i])
		if err != nil || len(raw) != size || base64.RawStdEncoding.EncodeToString(raw) != parts[i] {
			return false
		}
	}
	return true
}

func canonicalMailDigest(cfg *MailConfig) string {
	copyCfg := *cfg
	copyCfg.Mailboxes = append([]MailboxSpec{}, cfg.Mailboxes...)
	for i := range copyCfg.Mailboxes {
		if t := copyCfg.Mailboxes[i].ProofExpiresAt; t != nil {
			utc := t.UTC()
			copyCfg.Mailboxes[i].ProofExpiresAt = &utc
		}
	}
	sort.Slice(copyCfg.Mailboxes, func(i, j int) bool { return copyCfg.Mailboxes[i].ID < copyCfg.Mailboxes[j].ID })
	raw, _ := json.Marshal(copyCfg)
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

type mailState struct {
	AccountID  string            `json:"account_id"`
	Generation int64             `json:"generation"`
	Digest     string            `json:"digest,omitempty"`
	Tombstone  bool              `json:"tombstone,omitempty"`
	Deny       bool              `json:"deny,omitempty"`
	Deadline   *time.Time        `json:"deadline,omitempty"`
	Port       int               `json:"port,omitempty"`
	UID        uint32            `json:"uid,omitempty"`
	GID        uint32            `json:"gid,omitempty"`
	Mailboxes  map[string]string `json:"mailboxes,omitempty"`
}

func MailServiceName(username string) string { return "hosting-native-mail-" + username + ".service" }
func mailTimerName(username string) string {
	return "hosting-native-mail-" + username + "-expiry.timer"
}
func mailExpiryName(username string) string {
	return "hosting-native-mail-" + username + "-expiry.service"
}

func (m *MailManager) paths(username string) (string, string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", "", err
	}
	for _, p := range []string{m.cfg.ManagedRoot, m.cfg.ConfigRoot, m.cfg.RunRoot, m.cfg.SystemdDir} {
		if !filepath.IsAbs(p) || strings.IndexFunc(filepath.ToSlash(p), func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("/:._-", c))
		}) >= 0 {
			return "", "", ErrInvalidInput
		}
	}
	return filepath.Join(m.cfg.ConfigRoot, username), filepath.Join(m.cfg.ManagedRoot, username), nil
}

func (m *MailManager) readState(username string) (*mailState, error) {
	dir, _, err := m.paths(username)
	if err != nil {
		return nil, err
	}
	if err := sftpAncestors(m.cfg.ConfigRoot, false); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if _, exists, err := EnsureNoSymlink(dir); err != nil {
		return nil, err
	} else if !exists {
		return nil, nil
	}
	if err := sftpCheck(dir, true, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "state.json")
	if err := sftpCheck(path, false, 0o600); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st mailState
	if len(raw) > 32768 || json.Unmarshal(raw, &st) != nil || !mailAccountPattern.MatchString(st.AccountID) || st.Generation <= 0 || (!st.Tombstone && len(st.Digest) != 64) || len(st.Mailboxes) > MaxMailboxHistory {
		return nil, ErrOwnershipViolation
	}
	for id, address := range st.Mailboxes {
		if !mailboxIDPattern.MatchString(id) || address == "" {
			return nil, ErrOwnershipViolation
		}
	}
	return &st, nil
}

func (m *MailManager) saveState(username string, st *mailState) error {
	dir, _, err := m.paths(username)
	if err != nil {
		return err
	}
	if err := sftpAncestors(m.cfg.ConfigRoot, true); err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(dir); err != nil {
		return err
	} else if !exists {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
	}
	if err := sftpCheck(dir, true, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "state.json")
	if _, exists, err := EnsureNoSymlink(path); err != nil {
		return err
	} else if exists {
		if err := sftpCheck(path, false, 0o600); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, raw, 0o600)
}

func checkMailFence(st *mailState, cfg *MailConfig) error {
	if cfg == nil {
		if st != nil {
			return fmt.Errorf("%w: mail configuration required", ErrInvalidInput)
		}
		return nil
	}
	if !mailAccountPattern.MatchString(cfg.AccountID) || cfg.Generation <= 0 {
		return fmt.Errorf("%w: invalid mail identity", ErrInvalidInput)
	}
	if st != nil && (st.Tombstone || st.AccountID != cfg.AccountID || cfg.Generation < st.Generation || cfg.Generation == st.Generation && st.Digest != canonicalMailDigest(cfg)) {
		return fmt.Errorf("%w: stale or conflicting mail generation", ErrOwnershipViolation)
	}
	return nil
}

func (m *MailManager) command(ctx context.Context, name string, args ...string) error {
	_, code, err := m.cfg.Runner.Run(ctx, name, args...)
	if err != nil || code != 0 {
		return fmt.Errorf("mail %s failed", filepath.Base(name))
	}
	return nil
}

func (m *MailManager) rejectUnclaimed(username string) error {
	dir, _, err := m.paths(username)
	if err != nil {
		return err
	}
	for _, root := range []string{m.cfg.ConfigRoot, m.cfg.SystemdDir} {
		if err := sftpAncestors(root, false); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, path := range []string{dir, filepath.Join(m.cfg.SystemdDir, MailServiceName(username)), filepath.Join(m.cfg.SystemdDir, mailTimerName(username)), filepath.Join(m.cfg.SystemdDir, mailExpiryName(username))} {
		if _, exists, err := EnsureNoSymlink(path); err != nil {
			return err
		} else if exists {
			return fmt.Errorf("%w: unclaimed mail artifacts", ErrOwnershipViolation)
		}
	}
	links, err := m.enabledLinks(username)
	if err != nil {
		return err
	}
	if len(links) != 0 {
		return fmt.Errorf("%w: unclaimed mail enablement links", ErrOwnershipViolation)
	}
	return nil
}

func (m *MailManager) stop(ctx context.Context, username string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	for _, unit := range []string{MailServiceName(username), mailTimerName(username)} {
		_, code, err := m.cfg.Runner.Run(ctx, "/usr/bin/systemctl", "stop", unit)
		if (err != nil || code != 0) && code != 5 {
			return fmt.Errorf("mail stop failed")
		}
	}
	out, code, err := m.cfg.Runner.Run(ctx, "/usr/bin/systemctl", "show", MailServiceName(username), "--property=ActiveState,ControlGroup")
	if err != nil || code != 0 || (!strings.Contains(string(out), "ActiveState=inactive") && !strings.Contains(string(out), "ActiveState=failed")) {
		return fmt.Errorf("mail service did not stop")
	}
	return nil
}

// Prepare durably denies restart before stopping sessions. Rejected fences never mutate state or services.
func (m *MailManager) Prepare(ctx context.Context, username string, cfg *MailConfig) error {
	st, err := m.readState(username)
	if err != nil {
		return err
	}
	if err := checkMailFence(st, cfg); err != nil {
		return err
	}
	if cfg == nil {
		return m.rejectUnclaimed(username)
	}
	if err := ValidateMailConfig(cfg); err != nil {
		return err
	}
	for _, mailbox := range cfg.Mailboxes {
		if mailbox.ProofExpiresAt != nil && mailbox.ProofExpiresAt.After(m.cfg.Now().Add(7*24*time.Hour+5*time.Minute)) {
			return fmt.Errorf("%w: mail proof deadline exceeds seven days", ErrInvalidInput)
		}
	}
	if err := m.verifyUnits(username); err != nil {
		return err
	}
	if st == nil {
		if err := m.rejectUnclaimed(username); err != nil {
			return err
		}
		st = &mailState{Mailboxes: map[string]string{}}
	}
	st.AccountID, st.Generation, st.Digest, st.Deny = cfg.AccountID, cfg.Generation, canonicalMailDigest(cfg), true
	st.Deadline = nil
	if err := m.saveState(username, st); err != nil {
		return errors.Join(err, m.stop(ctx, username))
	}
	if err := m.stop(ctx, username); err != nil {
		return err
	}
	return nil
}

func (m *MailManager) CheckDelete(username, accountID string, generation int64) error {
	st, err := m.readState(username)
	if err != nil {
		return err
	}
	if st == nil && accountID == "" && generation == 0 {
		return m.rejectUnclaimed(username)
	}
	if !mailAccountPattern.MatchString(accountID) || generation <= 0 {
		return ErrInvalidInput
	}
	if st != nil && (st.AccountID != accountID || generation < st.Generation || generation == st.Generation && !st.Tombstone) {
		return fmt.Errorf("%w: stale mail deletion", ErrOwnershipViolation)
	}
	if st == nil {
		return m.rejectUnclaimed(username)
	}
	return m.verifyUnits(username)
}

// The reconciler calls this after verifying the existing account or deletion claim,
// before writing the claim or consulting dependencies needed for deletion.
func (m *MailManager) PrepareDelete(ctx context.Context, username, accountID string, generation int64) error {
	if err := m.CheckDelete(username, accountID, generation); err != nil {
		return err
	}
	st, err := m.readState(username)
	if err != nil {
		return err
	}
	if st == nil && accountID == "" {
		return nil
	}
	if err := m.saveState(username, &mailState{AccountID: accountID, Generation: generation, Tombstone: true}); err != nil {
		return errors.Join(err, m.stop(ctx, username))
	}
	return m.stop(ctx, username)
}

func (m *MailManager) verifyUnits(username string) error {
	if err := sftpAncestors(m.cfg.SystemdDir, false); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, name := range []string{MailServiceName(username), mailTimerName(username), mailExpiryName(username)} {
		path := filepath.Join(m.cfg.SystemdDir, name)
		if _, exists, err := EnsureNoSymlink(path); err != nil {
			return err
		} else if !exists {
			continue
		}
		if err := sftpCheck(path, false, 0o644); err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(string(raw), "# hosting-native-mail-v1 "+username+"\n") {
			return ErrOwnershipViolation
		}
	}
	_, err := m.enabledLinks(username)
	return err
}

func (m *MailManager) enabledLinks(username string) ([]string, error) {
	entries, err := os.ReadDir(m.cfg.SystemdDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var links []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".wants") && !strings.HasSuffix(entry.Name(), ".requires") {
			continue
		}
		dir := filepath.Join(m.cfg.SystemdDir, entry.Name())
		for _, name := range []string{MailServiceName(username), mailTimerName(username), mailExpiryName(username)} {
			path := filepath.Join(dir, name)
			// Validate the directory before inspecting a possibly dangling enable link.
			if err := sftpAncestors(dir, false); err != nil {
				return nil, err
			}
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if info.Mode()&os.ModeSymlink == 0 || mailCheckLinkOwnership(info) != nil {
				return nil, ErrOwnershipViolation
			}
			target, err := os.Readlink(path)
			if err != nil {
				return nil, err
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			if filepath.Clean(target) != filepath.Join(m.cfg.SystemdDir, name) {
				return nil, ErrOwnershipViolation
			}
			links = append(links, path)
		}
	}
	return links, nil
}

func (m *MailManager) Remove(ctx context.Context, username, accountID string, generation int64) error {
	if err := m.CheckDelete(username, accountID, generation); err != nil {
		return err
	}
	st, err := m.readState(username)
	if err != nil {
		return err
	}
	if st == nil && accountID == "" {
		return nil
	}
	if st == nil || !st.Tombstone {
		_, account, err := m.paths(username)
		if err != nil {
			return err
		}
		claim, err := deletionClaimPath(m.cfg.ManagedRoot, username)
		if err != nil {
			return err
		}
		if err := sftpAncestors(m.cfg.ManagedRoot, false); err != nil {
			return err
		}
		if err := sftpCheck(claim, false, 0o600); err != nil {
			return err
		}
		if _, err := readOwnershipRecord(claim, account, username); err != nil {
			return err
		}
	}
	if err := m.saveState(username, &mailState{AccountID: accountID, Generation: generation, Tombstone: true}); err != nil {
		return errors.Join(err, m.stop(ctx, username))
	}
	if err := m.stop(ctx, username); err != nil {
		return err
	}
	if err := m.verifyUnits(username); err != nil {
		return err
	}
	dir, _, _ := m.paths(username)
	links, err := m.enabledLinks(username)
	if err != nil {
		return err
	}
	for _, name := range []string{MailServiceName(username), mailTimerName(username)} {
		if _, exists, err := EnsureNoSymlink(filepath.Join(m.cfg.SystemdDir, name)); err != nil {
			return err
		} else if exists {
			if err := m.command(ctx, "/usr/bin/systemctl", "disable", name); err != nil {
				return err
			}
		}
	}
	// A missing unit can leave systemctl disable unable to remove its dangling link.
	// These links were checked against the exact owned unit destination above.
	for _, path := range links {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return err
		}
	}
	for _, path := range []string{filepath.Join(dir, "passwd"), filepath.Join(dir, "dovecot.conf"), filepath.Join(m.cfg.SystemdDir, MailServiceName(username)), filepath.Join(m.cfg.SystemdDir, mailTimerName(username)), filepath.Join(m.cfg.SystemdDir, mailExpiryName(username))} {
		if err := m.removeArtifact(path); err != nil {
			return err
		}
	}
	return m.command(ctx, "/usr/bin/systemctl", "daemon-reload")
}

func (m *MailManager) removeArtifact(path string) error {
	if err := sftpAncestors(filepath.Dir(path), false); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if _, exists, err := EnsureNoSymlink(path); err != nil {
		return err
	} else if !exists {
		return nil
	}
	if err := sftpCheck(path, false, 0); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func (m *MailManager) writeArtifact(path string, raw []byte, mode os.FileMode) error {
	if err := sftpAncestors(filepath.Dir(path), false); err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(path); err != nil {
		return err
	} else if exists {
		if err := sftpCheck(path, false, mode); err != nil {
			return err
		}
	}
	return WriteFileAtomic(path, raw, mode)
}

// The app sandbox must mount its inaccessible paths before any hosting process starts.
func (m *MailManager) PrepareStorage(ctx context.Context, username string, cfg *MailConfig) error {
	st, err := m.readState(username)
	if err != nil {
		return err
	}
	if err := checkMailFence(st, cfg); err != nil {
		return err
	}
	if cfg == nil {
		return nil
	}
	if err := ValidateMailConfig(cfg); err != nil {
		return err
	}
	if err := m.cfg.Quota.Probe(ctx); err != nil {
		return ErrQuotaUnavailable
	}
	_, account, err := m.paths(username)
	if err != nil {
		return err
	}
	if err := sftpAncestors(account, false); err != nil {
		return err
	}
	marker, err := ReadAndVerifyOwnershipMarker(account, username)
	if err != nil {
		return err
	}
	if err := sftpCheck(filepath.Join(account, OwnershipMarkerFile), false, 0); err != nil {
		return err
	}
	if _, _, err := m.identity(username, marker); err != nil {
		return err
	}
	if err := mailRootDirectory(filepath.Join(account, "mail")); err != nil {
		return err
	}
	if err := sftpAncestors(m.cfg.RunRoot, true); err != nil {
		return err
	}
	return sftpCheck(m.cfg.RunRoot, true, 0o755)
}

func (m *MailManager) Apply(ctx context.Context, username string, cfg *MailConfig, suspended bool) (retErr error) {
	if err := m.Prepare(ctx, username, cfg); err != nil {
		return err
	}
	if cfg == nil {
		return nil
	}
	defer func() {
		if retErr != nil {
			st, err := m.readState(username)
			if err == nil && st != nil {
				st.Deny = true
				err = m.saveState(username, st)
			}
			retErr = errors.Join(retErr, err, m.stop(ctx, username))
		}
	}()
	if err := ValidateMailConfig(cfg); err != nil {
		return err
	}
	if err := m.PrepareStorage(ctx, username, cfg); err != nil {
		return err
	}
	dir, account, err := m.paths(username)
	if err != nil {
		return err
	}
	if err := sftpAncestors(account, false); err != nil {
		return err
	}
	marker, err := ReadAndVerifyOwnershipMarker(account, username)
	if err != nil {
		return err
	}
	if err := sftpCheck(filepath.Join(account, OwnershipMarkerFile), false, 0); err != nil {
		return err
	}
	uid, gid, err := m.identity(username, marker)
	if err != nil {
		return err
	}
	st, err := m.readState(username)
	if err != nil {
		return err
	}
	if st.UID != 0 && (st.UID != uid || st.GID != gid) {
		return ErrOwnershipViolation
	}
	st.UID, st.GID, st.Port = uid, gid, cfg.Port
	if st.Mailboxes == nil {
		st.Mailboxes = map[string]string{}
	}
	for _, mb := range cfg.Mailboxes {
		address, owned := st.Mailboxes[mb.ID]
		if owned && address != mb.Address {
			return fmt.Errorf("%w: mailbox ID is not owned", ErrOwnershipViolation)
		}
		if !owned && mb.State == "absent" {
			if _, exists, err := EnsureNoSymlinkTree(account, "mail/"+mb.ID); err != nil {
				return err
			} else if exists {
				return fmt.Errorf("%w: absent mailbox has unowned data", ErrOwnershipViolation)
			}
			continue
		}
		if mb.State == "present" {
			st.Mailboxes[mb.ID] = mb.Address
		}
	}
	if len(st.Mailboxes) > MaxMailboxHistory {
		return fmt.Errorf("%w: mailbox history exhausted", ErrInvalidInput)
	}
	if err := m.saveState(username, st); err != nil {
		return err
	}
	mailRoot := filepath.Join(account, "mail")
	if err := mailRootDirectory(mailRoot); err != nil {
		return err
	}
	var passwd strings.Builder
	var earliest *time.Time
	now := m.cfg.Now()
	for _, mb := range cfg.Mailboxes {
		if mb.State == "absent" {
			if _, owned := st.Mailboxes[mb.ID]; !owned {
				continue
			}
			if err := mailPurge(mailRoot, mb.ID, uid, gid); err != nil {
				return err
			}
			continue
		}
		if err := mailLeafDirectory(filepath.Join(mailRoot, mb.ID), uid, gid); err != nil {
			return err
		}
		if suspended || cfg.Suspended || !mb.ProofVerified || !mb.DomainPresent || mb.ProofExpiresAt == nil || !mb.ProofExpiresAt.After(now) {
			continue
		}
		if mb.ProofExpiresAt.After(now.Add(7*24*time.Hour + 5*time.Minute)) {
			return fmt.Errorf("%w: mail proof deadline exceeds seven days", ErrInvalidInput)
		}
		deadline := mb.ProofExpiresAt.UTC()
		if earliest == nil || deadline.Before(*earliest) {
			earliest = &deadline
		}
		fmt.Fprintf(&passwd, "%s:%s:%d:%d::%s::\n", mb.Address, mb.PasswordHash, uid, gid, filepath.ToSlash(filepath.Join(mailRoot, mb.ID)))
	}
	if err := m.writeArtifact(filepath.Join(dir, "passwd"), []byte(passwd.String()), 0o600); err != nil {
		return err
	}
	if earliest == nil {
		return nil
	}
	if err := sftpAncestors(m.cfg.SystemdDir, true); err != nil {
		return err
	}
	for path, content := range map[string]string{
		filepath.Join(dir, "dovecot.conf"):                         renderMailConfig(username, cfg.Port, uid, gid, dir, filepath.Join(m.cfg.RunRoot, username)),
		filepath.Join(m.cfg.SystemdDir, MailServiceName(username)): renderMailUnit(username, account, dir),
		filepath.Join(m.cfg.SystemdDir, mailTimerName(username)):   renderMailTimer(username, *earliest),
		filepath.Join(m.cfg.SystemdDir, mailExpiryName(username)):  renderMailExpiry(username),
	} {
		mode := os.FileMode(0o644)
		if strings.HasSuffix(path, "dovecot.conf") {
			mode = 0o600
		}
		if err := m.writeArtifact(path, []byte(content), mode); err != nil {
			return err
		}
	}
	if err := m.command(ctx, "/usr/bin/doveconf", "-c", filepath.Join(dir, "dovecot.conf"), "-h", "protocols"); err != nil {
		return err
	}
	if err := m.command(ctx, "/usr/bin/systemctl", "daemon-reload"); err != nil {
		return err
	}
	st.Deny, st.Deadline = false, earliest
	if err := m.saveState(username, st); err != nil {
		return err
	}
	if err := m.Guard(username); err != nil {
		return err
	}
	if err := m.command(ctx, "/usr/bin/systemctl", "enable", "--now", mailTimerName(username)); err != nil {
		return err
	}
	if err := m.command(ctx, "/usr/bin/systemctl", "enable", "--now", MailServiceName(username)); err != nil {
		return err
	}
	status, err := m.Status(ctx, username)
	if err != nil {
		return err
	}
	if !status.Running {
		return fmt.Errorf("mail service failed to become active")
	}
	return nil
}

func (m *MailManager) Guard(username string) error {
	st, err := m.readState(username)
	if err != nil {
		return err
	}
	if st == nil || st.Tombstone || st.Deny || st.Deadline == nil || !st.Deadline.After(m.cfg.Now()) || st.Deadline.After(m.cfg.Now().Add(7*24*time.Hour+5*time.Minute)) || st.Port < MinMailPort || st.Port > MaxMailPort {
		return fmt.Errorf("mail startup denied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := m.cfg.Quota.Probe(ctx); err != nil {
		return ErrQuotaUnavailable
	}
	dir, account, err := m.paths(username)
	if err != nil {
		return err
	}
	claim, err := deletionClaimPath(m.cfg.ManagedRoot, username)
	if err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(claim); err != nil || exists {
		return ErrOwnershipViolation
	}
	if err := sftpCheck(filepath.Join(account, "mail"), true, 0o711); err != nil {
		return err
	}
	if _, exists, err := EnsureNoSymlink(filepath.Join(m.cfg.RunRoot, username)); err != nil {
		return err
	} else if exists {
		if err := sftpAncestors(filepath.Join(m.cfg.RunRoot, username), false); err != nil {
			return err
		}
	}
	if err := sftpAncestors(account, false); err != nil {
		return err
	}
	marker, err := ReadAndVerifyOwnershipMarker(account, username)
	if err != nil {
		return err
	}
	if err := sftpCheck(filepath.Join(account, OwnershipMarkerFile), false, 0); err != nil {
		return err
	}
	uid, gid, err := m.identity(username, marker)
	if err != nil {
		return err
	}
	if uid != st.UID || gid != st.GID {
		return ErrOwnershipViolation
	}
	for path, mode := range map[string]os.FileMode{filepath.Join(dir, "passwd"): 0o600, filepath.Join(dir, "dovecot.conf"): 0o600, filepath.Join(m.cfg.SystemdDir, MailServiceName(username)): 0o644, filepath.Join(m.cfg.SystemdDir, mailTimerName(username)): 0o644, filepath.Join(m.cfg.SystemdDir, mailExpiryName(username)): 0o644} {
		if err := sftpAncestors(filepath.Dir(path), false); err != nil {
			return err
		}
		if err := sftpCheck(path, false, mode); err != nil {
			return err
		}
	}
	return nil
}

func (m *MailManager) Status(ctx context.Context, username string) (MailStatus, error) {
	st, err := m.readState(username)
	if err != nil {
		return MailStatus{}, err
	}
	if st == nil || st.Tombstone {
		return MailStatus{}, nil
	}
	status := MailStatus{Available: true, Port: st.Port}
	out, code, err := m.cfg.Runner.Run(ctx, "/usr/bin/systemctl", "show", MailServiceName(username), "--property=ActiveState,Slice,ControlGroup")
	if err != nil || code != 0 {
		return MailStatus{}, fmt.Errorf("mail status unavailable")
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			values[k] = v
		}
	}
	status.Running = values["ActiveState"] == "active"
	if status.Running {
		if err := m.Guard(username); err != nil {
			return MailStatus{}, err
		}
		if values["Slice"] != SystemdSliceName(username) || !strings.HasSuffix(values["ControlGroup"], "/"+SystemdSliceName(username)+"/"+MailServiceName(username)) {
			return MailStatus{}, ErrOwnershipViolation
		}
	}
	return status, nil
}

func (r *Reconciler) MailStatus(ctx context.Context, username string) (MailStatus, error) {
	if err := ValidateUsername(username); err != nil {
		return MailStatus{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	release, err := r.acquireLock(ctx)
	if err != nil {
		return MailStatus{}, err
	}
	defer release()
	if r.cfg.Mail == nil {
		return MailStatus{}, fmt.Errorf("mail manager unavailable")
	}
	account, err := ManagedAccountDir(r.cfg.ManagedRoot, username)
	if err != nil {
		return MailStatus{}, err
	}
	claim, err := deletionClaimPath(r.cfg.ManagedRoot, username)
	if err != nil {
		return MailStatus{}, err
	}
	if _, exists, err := EnsureNoSymlink(claim); err != nil || exists {
		return MailStatus{}, ErrOwnershipViolation
	}
	if _, err := ReadAndVerifyOwnershipMarker(account, username); err != nil {
		return MailStatus{}, err
	}
	if err := r.cfg.Backend.VerifyOwnershipSecurity(account, filepath.Join(account, OwnershipMarkerFile)); err != nil {
		return MailStatus{}, err
	}
	return r.cfg.Mail.Status(ctx, username)
}
