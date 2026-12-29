package node

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const DefaultDatabaseBackupRoot = "/var/lib/hosting-native-database-backups"
const MaxDatabaseBackupBytes int64 = 64 << 20

var backupHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var backupIDPattern = regexp.MustCompile(`^bkp_[a-f0-9]{24}$`)
var errBackup = errors.New("database backup operation failed")

type DatabaseBackupRequest struct {
	Username   string `json:"username"`
	AccountID  string `json:"account_id"`
	Generation int64  `json:"generation"`
	BackupID   string `json:"backup_id"`
	DatabaseID string `json:"database_id"`
	Engine     string `json:"engine"`
	Name       string `json:"name"`
}
type DatabaseBackupResult struct {
	Status    string `json:"status"`
	ID        string `json:"id"`
	Engine    string `json:"engine"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}
type backupRecord struct {
	Request DatabaseBackupRequest
	Result  DatabaseBackupResult
	Deleted bool
}
type backupRestore struct {
	Request  DatabaseBackupRequest
	Complete bool
	Result   DatabaseBackupResult
}
type backupFresh struct {
	Name       string
	Engine     string
	Generation int64
}
type backupLedger struct {
	Operation        string
	OperationRequest DatabaseBackupRequest
	Fresh            map[string]backupFresh
	AccountID        string
	Generation       int64
	Deleting         bool
	Records          map[string]backupRecord
	Restores         map[string]backupRestore
}

// Executor receives only validated identities and parent-owned streams.
type DatabaseBackupExecutor interface {
	Dump(context.Context, DatabaseBackupRequest, io.Writer) error
	Empty(context.Context, DatabaseBackupRequest) error
	Restore(context.Context, DatabaseBackupRequest, io.Reader) error
}
type DatabaseBackupManager struct {
	Root        string
	ManagedRoot string
	Databases   *DatabaseManager
	capacity    func(string) error
	Executor    DatabaseBackupExecutor
	mu          sync.Mutex
}

func NewDatabaseBackupManager(managedRoot string, databases *DatabaseManager) *DatabaseBackupManager {
	return &DatabaseBackupManager{Root: DefaultDatabaseBackupRoot, ManagedRoot: managedRoot, Databases: databases, Executor: nativeBackupExecutor{}}
}
func validateBackupRequest(q DatabaseBackupRequest) error {
	if ValidateUsername(q.Username) != nil || !databaseAccountIDPattern.MatchString(q.AccountID) || q.Generation < 1 || !backupIDPattern.MatchString(q.BackupID) || !databaseIDPattern.MatchString(q.DatabaseID) || !databaseLabelPattern.MatchString(q.Name) || (q.Engine != "postgresql" && q.Engine != "mariadb") {
		return ErrInvalidInput
	}
	return nil
}
func (m *DatabaseBackupManager) load(username string) (*backupLedger, error) {
	if ValidateUsername(username) != nil {
		return nil, ErrInvalidInput
	}
	if err := backupSecureRoot(m.Root); err != nil {
		return nil, err
	}
	p := filepath.Join(m.Root, username+".json")
	l := &backupLedger{Records: map[string]backupRecord{}, Restores: map[string]backupRestore{}}
	f, err := backupOpen(p)
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, e := f.Stat(); e != nil || info.Size() > 128<<10 {
		return nil, ErrOwnershipViolation
	}
	d := json.NewDecoder(io.LimitReader(f, 128<<10))
	d.DisallowUnknownFields()
	if d.Decode(l) != nil || d.Decode(new(any)) != io.EOF || l.Records == nil || l.Restores == nil || len(l.Records) > 40 || len(l.Restores) > 40 || len(l.Fresh) > 40 || !databaseAccountIDPattern.MatchString(l.AccountID) || l.Generation < 1 {
		return nil, ErrOwnershipViolation
	}
	for id, r := range l.Records {
		if id != r.Request.BackupID || validateBackupRequest(r.Request) != nil || r.Request.Username != username || r.Request.AccountID != l.AccountID {
			return nil, ErrOwnershipViolation
		}
	}
	for id, r := range l.Records {
		if r.Result.Status != "" && (r.Result.Status != "ready" || r.Result.ID != id || r.Result.Engine != r.Request.Engine || r.Result.SizeBytes <= 0 || r.Result.SizeBytes > MaxDatabaseBackupBytes || !backupHashPattern.MatchString(r.Result.SHA256)) {
			return nil, ErrOwnershipViolation
		}
	}
	for id, r := range l.Fresh {
		if !databaseIDPattern.MatchString(id) || !databaseLabelPattern.MatchString(r.Name) || (r.Engine != "postgresql" && r.Engine != "mariadb") || r.Generation < 1 || r.Generation > l.Generation {
			return nil, ErrOwnershipViolation
		}
	}
	if l.Operation != "" && (validateBackupRequest(l.OperationRequest) != nil || l.OperationRequest.Generation != l.Generation || l.OperationRequest.AccountID != l.AccountID || l.OperationRequest.Username != username || (l.Operation != "create" && l.Operation != "restore" && l.Operation != "delete")) {
		return nil, ErrOwnershipViolation
	}
	for id, r := range l.Restores {
		if id != r.Request.DatabaseID || validateBackupRequest(r.Request) != nil || r.Request.Username != username || r.Request.AccountID != l.AccountID {
			return nil, ErrOwnershipViolation
		}
	}
	return l, nil
}
func (m *DatabaseBackupManager) save(username string, l *backupLedger) error {
	b, err := json.Marshal(l)
	if err != nil || len(b) > 128<<10 {
		return errBackup
	}
	return backupPublish(m.Root, filepath.Join(m.Root, username+".json"), b)
}
func (m *DatabaseBackupManager) fence(l *backupLedger, account string, generation int64) error {
	if l.Deleting || (l.AccountID != "" && (l.AccountID != account || generation < l.Generation)) {
		return ErrOwnershipViolation
	}
	if generation > l.Generation {
		l.Operation = ""
		l.OperationRequest = DatabaseBackupRequest{}
	}
	l.AccountID = account
	l.Generation = generation
	return nil
}
func (m *DatabaseBackupManager) CheckApply(username, account string, generation int64, specs []DatabaseSpec) error {
	if ValidateDatabaseSpecs(specs) != nil {
		return ErrInvalidInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	l, err := m.load(username)
	if err != nil {
		return err
	}
	if !databaseAccountIDPattern.MatchString(account) || generation < 1 {
		if l.AccountID == "" {
			return nil
		}
		return ErrOwnershipViolation
	}
	if generation > l.Generation || l.Fresh == nil {
		l.Fresh = map[string]backupFresh{}
	}
	if m.Databases != nil {
		d, e := m.Databases.load(username)
		if e != nil {
			return e
		}
		known := map[string]bool{}
		if d != nil {
			for _, r := range d.Databases {
				known[r.ID] = true
			}
		}
		for _, r := range specs {
			if r.State == "present" && !known[r.ID] {
				l.Fresh[r.ID] = backupFresh{Name: r.Name, Engine: r.Engine, Generation: generation}
			}
		}
	}
	if err = m.fence(l, account, generation); err != nil {
		return err
	}
	return m.save(username, l)
}
func (m *DatabaseBackupManager) PrepareDelete(username, account string, generation int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ValidateUsername(username) != nil || !databaseAccountIDPattern.MatchString(account) || generation < 1 {
		return ErrInvalidInput
	}
	l, err := m.load(username)
	if err != nil {
		return err
	}
	if l.AccountID != "" && (l.AccountID != account || generation < l.Generation || (generation == l.Generation && !l.Deleting)) {
		return ErrOwnershipViolation
	}
	l.AccountID = account
	l.Generation = generation
	l.Operation = ""
	l.OperationRequest = DatabaseBackupRequest{}
	l.Deleting = true
	return m.save(username, l)
}
func (m *DatabaseBackupManager) Cleanup(username, account string, generation int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, err := m.load(username)
	if err != nil {
		return err
	}
	if !l.Deleting || l.AccountID != account || l.Generation != generation {
		return ErrOwnershipViolation
	}
	for id := range l.Records {
		if err = m.removeArchive(username, id); err != nil {
			return err
		}
	}
	entries, e := os.ReadDir(m.Root)
	if e != nil {
		return e
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".dump-"+username+"-") || strings.HasPrefix(entry.Name(), ".ledger-"+username+"-") {
			p := filepath.Join(m.Root, entry.Name())
			f, e := backupOpen(p)
			if e != nil {
				return e
			}
			f.Close()
			if e = os.Remove(p); e != nil {
				return e
			}
		}
	}
	l.Records = map[string]backupRecord{}
	l.Restores = map[string]backupRestore{}
	l.Fresh = nil
	l.Operation = ""
	l.OperationRequest = DatabaseBackupRequest{}
	return m.save(username, l)
}
func (m *DatabaseBackupManager) archive(username, id string) string {
	return filepath.Join(m.Root, username+"-"+id+".archive")
}
func (m *DatabaseBackupManager) removeArchive(username, id string) error {
	if !backupIDPattern.MatchString(id) {
		return ErrOwnershipViolation
	}
	f, err := backupOpen(m.archive(username, id))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	f.Close()
	if err = os.Remove(m.archive(username, id)); err != nil {
		return err
	}
	return backupSync(m.Root)
}
func (m *DatabaseBackupManager) verify(q DatabaseBackupRequest, op string) error {
	if m.Databases == nil {
		return errBackup
	}
	d, err := m.Databases.load(q.Username)
	if err != nil {
		return err
	}
	if d == nil && op == "delete" {
		return nil
	}
	if d == nil || d.Deleted || d.Deleting || (d.AccountID != "" && (d.AccountID != q.AccountID || q.Generation < d.Generation)) {
		return ErrOwnershipViolation
	}
	for _, r := range d.Databases {
		if r.ID == q.DatabaseID && r.Name == q.Name && r.Engine == q.Engine && r.Claimed && (op == "delete" || r.State == "present") {
			return nil
		}
	}
	if op == "delete" {
		return nil
	}
	return ErrOwnershipViolation
}
func (m *DatabaseBackupManager) Execute(ctx context.Context, op string, q DatabaseBackupRequest) (DatabaseBackupResult, error) {
	var zero DatabaseBackupResult
	if validateBackupRequest(q) != nil || (op != "create" && op != "restore" && op != "delete") {
		return zero, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultMutationTimeout)
	defer cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	l, err := m.load(q.Username)
	if err != nil {
		return zero, err
	}
	if err = m.fence(l, q.AccountID, q.Generation); err != nil {
		return zero, err
	}
	if err = m.verify(q, op); err != nil {
		return zero, err
	}
	if l.Operation != "" && (l.Operation != op || l.OperationRequest != q) {
		return zero, ErrOwnershipViolation
	}
	l.Operation = op
	l.OperationRequest = q
	if err = m.save(q.Username, l); err != nil {
		return zero, err
	}
	r, found := l.Records[q.BackupID]
	if op != "restore" && found && (r.Request.DatabaseID != q.DatabaseID || r.Request.Name != q.Name || r.Request.Engine != q.Engine) {
		return zero, ErrOwnershipViolation
	}
	if op == "delete" {
		if !found {
			if len(l.Records) >= 40 {
				return zero, errBackup
			}
			r.Request = q
		}
		r.Deleted = true
		l.Records[q.BackupID] = r
		if err = m.save(q.Username, l); err != nil {
			return zero, err
		}
		if err = m.removeArchive(q.Username, q.BackupID); err != nil {
			return zero, err
		}
		return DatabaseBackupResult{Status: "absent", ID: q.BackupID, Engine: q.Engine}, nil
	}
	if found && r.Deleted {
		return zero, ErrOwnershipViolation
	}
	if op == "restore" {
		if !found || r.Result.Status != "ready" || r.Request.Engine != q.Engine || r.Request.DatabaseID == q.DatabaseID {
			return zero, ErrOwnershipViolation
		}
		if j, ok := l.Restores[q.DatabaseID]; ok {
			if j.Request != q {
				return zero, ErrOwnershipViolation
			}
			if j.Complete {
				return j.Result, nil
			}
			return zero, fmt.Errorf("restore outcome uncertain; create a new clone")
		}
		fresh, ok := l.Fresh[q.DatabaseID]
		if !ok || fresh.Generation != q.Generation || fresh.Name != q.Name || fresh.Engine != q.Engine {
			return zero, ErrOwnershipViolation
		}
		if len(l.Restores) >= 40 {
			return zero, errBackup
		}
		f, err := m.verifiedArchive(q.Username, r.Result)
		if err != nil {
			return zero, err
		}
		defer f.Close()
		if m.capacity != nil {
			err = m.capacity(m.Root)
		} else {
			err = backupFreeSpace(m.Root, uint64((1<<30)+MaxDatabaseBackupBytes))
		}
		if err != nil {
			return zero, errBackup
		}
		if err = m.Executor.Empty(ctx, q); err != nil {
			return zero, err
		}
		l.Restores[q.DatabaseID] = backupRestore{Request: q}
		if err = m.save(q.Username, l); err != nil {
			return zero, err
		}
		if err = m.Executor.Restore(ctx, q, f); err != nil {
			return zero, errBackup
		}
		result := r.Result
		result.Status = "restored"
		l.Restores[q.DatabaseID] = backupRestore{Request: q, Complete: true, Result: result}
		if err = m.save(q.Username, l); err != nil {
			return zero, err
		}
		return result, nil
	}
	if found && r.Result.Status == "ready" {
		f, e := m.verifiedArchive(q.Username, r.Result)
		if e != nil {
			return zero, e
		}
		f.Close()
		return r.Result, nil
	}

	if existing, e := backupOpen(m.archive(q.Username, q.BackupID)); e == nil {
		defer existing.Close()
		if !found {
			return zero, ErrOwnershipViolation
		}
		h := sha256.New()
		n, e := io.Copy(h, io.LimitReader(existing, MaxDatabaseBackupBytes+1))
		if e != nil || n <= 0 || n > MaxDatabaseBackupBytes {
			return zero, errBackup
		}
		result := DatabaseBackupResult{Status: "ready", ID: q.BackupID, Engine: q.Engine, SizeBytes: n, SHA256: hex.EncodeToString(h.Sum(nil))}
		l.Records[q.BackupID] = backupRecord{Request: r.Request, Result: result}
		if e = m.save(q.Username, l); e != nil {
			return zero, e
		}
		return result, nil
	} else if !os.IsNotExist(e) {
		return zero, e
	}
	if !found && len(l.Records) >= 40 {
		return zero, errBackup
	}
	present := 0
	var accountBytes int64
	for _, r := range l.Records {
		if !r.Deleted {
			present++
			accountBytes += r.Result.SizeBytes
		}
	}
	physical, err := backupAccountBytes(m.Root, q.Username)
	if err != nil {
		return zero, err
	}
	if physical > accountBytes {
		accountBytes = physical
	}
	if (!found && present >= 10) || accountBytes+MaxDatabaseBackupBytes > 512<<20 {
		return zero, errBackup
	}
	capacity := m.capacity
	if capacity == nil {
		capacity = backupCapacity
	}
	if err = capacity(m.Root); err != nil {
		return zero, err
	}
	// Persist the immutable source claim before starting the dumper.
	l.Records[q.BackupID] = backupRecord{Request: q}
	if err = m.save(q.Username, l); err != nil {
		return zero, err
	}
	f, err := os.CreateTemp(m.Root, ".dump-"+q.Username+"-")
	if err != nil {
		return zero, err
	}
	defer func() { f.Close(); os.Remove(f.Name()) }()
	w := &backupLimitWriter{w: f, left: MaxDatabaseBackupBytes}
	if err = m.Executor.Dump(ctx, q, w); err != nil || w.exceeded {
		return zero, errBackup
	}
	if err = f.Sync(); err != nil {
		return zero, err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return zero, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n <= 0 {
		return zero, errBackup
	}
	result := DatabaseBackupResult{Status: "ready", ID: q.BackupID, Engine: q.Engine, SizeBytes: n, SHA256: hex.EncodeToString(h.Sum(nil))}
	if existing, e := backupOpen(m.archive(q.Username, q.BackupID)); e == nil {
		existing.Close()
		return zero, ErrOwnershipViolation
	} else if !os.IsNotExist(e) {
		return zero, e
	}
	if err = f.Close(); err != nil {
		return zero, err
	}
	if err = os.Rename(f.Name(), m.archive(q.Username, q.BackupID)); err != nil {
		return zero, err
	}
	if err = backupSync(m.Root); err != nil {
		return zero, err
	}
	l.Records[q.BackupID] = backupRecord{Request: q, Result: result}
	if err = m.save(q.Username, l); err != nil {
		return zero, err
	}
	return result, nil
}
func (m *DatabaseBackupManager) verifiedArchive(username string, r DatabaseBackupResult) (*os.File, error) {
	if !backupIDPattern.MatchString(r.ID) || r.SizeBytes <= 0 || r.SizeBytes > MaxDatabaseBackupBytes || len(r.SHA256) != 64 {
		return nil, errBackup
	}
	f, err := backupOpen(m.archive(username, r.ID))
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, MaxDatabaseBackupBytes+1))
	if err != nil || n != r.SizeBytes || hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		f.Close()
		return nil, errBackup
	}
	_, err = f.Seek(0, 0)
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

type backupLimitWriter struct {
	w        io.Writer
	left     int64
	exceeded bool
}

func (w *backupLimitWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.left {
		w.exceeded = true
		return 0, errBackup
	}
	n, e := w.w.Write(p)
	w.left -= int64(n)
	return n, e
}
