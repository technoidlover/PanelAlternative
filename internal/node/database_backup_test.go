package node

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type fakeBackupExecutor struct {
	dumps, empties, imports         int
	failDump, failRestore, nonempty bool
	payload                         []byte
	imported                        []byte
	dump                            func(io.Writer) error
}

func (f *fakeBackupExecutor) Dump(ctx context.Context, q DatabaseBackupRequest, w io.Writer) error {
	f.dumps++
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > DefaultMutationTimeout {
		return errors.New("unbounded dump")
	}
	if f.dump != nil {
		return f.dump(w)
	}
	if f.failDump {
		w.Write([]byte("partial"))
		return errors.New("secret SQL")
	}
	_, e := w.Write(f.payload)
	return e
}
func (f *fakeBackupExecutor) Empty(context.Context, DatabaseBackupRequest) error {
	f.empties++
	if f.nonempty {
		return ErrOwnershipViolation
	}
	return nil
}
func (f *fakeBackupExecutor) Restore(_ context.Context, _ DatabaseBackupRequest, r io.Reader) error {
	f.imports++
	f.imported, _ = io.ReadAll(r)
	if f.failRestore {
		return errors.New("partial import")
	}
	return nil
}

func backupFixture(t *testing.T, engine string) (*DatabaseBackupManager, *fakeBackupExecutor, DatabaseBackupRequest) {
	t.Helper()
	root := t.TempDir()
	// Linux storage intentionally requires root-owned ancestors without writable
	// /tmp. Keep these tests available to privileged native CI under /root.
	if runtime.GOOS == "linux" {
		if os.Geteuid() != 0 {
			t.Skip("root-owned backup storage required")
		}
		var err error
		root, err = os.MkdirTemp("/root", "backup-test-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(root) })
	}
	db, store, _, _ := databaseTestManager()
	q := DatabaseBackupRequest{Username: "alice", AccountID: "host_" + strings.Repeat("a", 24), Generation: 2, BackupID: "bkp_" + strings.Repeat("b", 24), DatabaseID: "db_" + strings.Repeat("c", 24), Engine: engine, Name: "source"}
	spec := DatabaseSpec{ID: q.DatabaseID, Engine: engine, Name: q.Name, State: "present"}
	if err := store.Save(&DatabaseManifest{Version: 1, Username: q.Username, Roles: map[string]bool{engine: true}, Databases: []DatabaseRecord{{DatabaseSpec: spec, Claimed: true, DatabaseName: databasePhysicalName(q.Username, q.Name)}}}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBackupExecutor{payload: []byte("trusted dump\x00payload")}
	m := NewDatabaseBackupManager(filepath.Join(root, "homes"), db)
	m.Root = filepath.Join(root, "archives")
	m.Executor = f
	m.capacity = func(string) error { return nil }
	return m, f, q
}
func backupClone(t *testing.T, m *DatabaseBackupManager, q DatabaseBackupRequest) DatabaseBackupRequest {
	t.Helper()
	q.Generation++
	q.DatabaseID = "db_" + strings.Repeat("d", 24)
	q.Name = "clone"
	d, err := m.Databases.load(q.Username)
	if err != nil {
		t.Fatal(err)
	}
	spec := DatabaseSpec{ID: q.DatabaseID, Engine: q.Engine, Name: q.Name, State: "present"}
	specs := append(recordsToSpecs(d.Databases), spec)
	if err = m.CheckApply(q.Username, q.AccountID, q.Generation, specs); err != nil {
		t.Fatal(err)
	}
	d.Databases = append(d.Databases, DatabaseRecord{DatabaseSpec: spec, Claimed: true, DatabaseName: databasePhysicalName(q.Username, q.Name)})
	if err = m.Databases.Store.Save(d); err != nil {
		t.Fatal(err)
	}
	return q
}
func TestDatabaseBackupRoundTripAndLostResponse(t *testing.T) {
	for _, engine := range []string{"postgresql", "mariadb"} {
		t.Run(engine, func(t *testing.T) {
			m, f, q := backupFixture(t, engine)
			ctx := context.Background()
			r, err := m.Execute(ctx, "create", q)
			if err != nil || r.Status != "ready" || len(r.SHA256) != 64 || r.SizeBytes != int64(len(f.payload)) {
				t.Fatalf("create %+v %v", r, err)
			}
			if _, err = m.Execute(ctx, "create", q); err != nil || f.dumps != 1 {
				t.Fatalf("create retry: %v dumps=%d", err, f.dumps)
			}
			clone := backupClone(t, m, q)
			// Source removal does not invalidate the archive or its retained identity.
			d, _ := m.Databases.load(q.Username)
			d.Databases = d.Databases[1:]
			if err = m.Databases.Store.Save(d); err != nil {
				t.Fatal(err)
			}
			restored, err := m.Execute(ctx, "restore", clone)
			if err != nil || restored.Status != "restored" || !bytes.Equal(f.imported, f.payload) {
				t.Fatalf("restore %+v %v", restored, err)
			}
			// Normal Apply repeats after an API response was lost; application writes have
			// made the target nonempty. A fresh manager must still return durable success.
			f.nonempty = true
			if err = m.CheckApply(clone.Username, clone.AccountID, clone.Generation, recordsToSpecs(d.Databases)); err != nil {
				t.Fatal(err)
			}
			restarted := NewDatabaseBackupManager(m.ManagedRoot, m.Databases)
			restarted.Root = m.Root
			restarted.Executor = f
			again, err := restarted.Execute(ctx, "restore", clone)
			if err != nil || again != restored || f.imports != 1 || f.empties != 1 {
				t.Fatalf("replayed import: %+v %v imports=%d empties=%d", again, err, f.imports, f.empties)
			}
			q.Generation = 4
			absent, err := m.Execute(ctx, "delete", q)
			if err != nil || absent.Status != "absent" || absent.SizeBytes != 0 || absent.SHA256 != "" {
				t.Fatalf("delete %+v %v", absent, err)
			}
			if _, err = m.Execute(ctx, "delete", q); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(m.archive(q.Username, q.BackupID)); !os.IsNotExist(err) {
				t.Fatal("archive survives delete")
			}
			q.Generation++
			if _, err = m.Execute(ctx, "create", q); err == nil {
				t.Fatal("backup tombstone reused")
			}
		})
	}
}

func TestDatabaseBackupGenerationAndPermanentFence(t *testing.T) {
	m, _, q := backupFixture(t, "postgresql")
	ctx := context.Background()
	if _, err := m.Execute(ctx, "create", q); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckApply(q.Username, q.AccountID, 10, nil); err != nil {
		t.Fatal(err)
	}
	q.Generation = 9
	if _, err := m.Execute(ctx, "delete", q); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("stale job: %v", err)
	}
	if err := m.PrepareDelete(q.Username, q.AccountID, 10); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("same generation delete: %v", err)
	}
	if err := m.PrepareDelete(q.Username, q.AccountID, 11); err != nil {
		t.Fatal(err)
	}
	if err := m.PrepareDelete(q.Username, q.AccountID, 11); err != nil {
		t.Fatal(err)
	}
	if err := m.Cleanup(q.Username, q.AccountID, 11); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckApply(q.Username, q.AccountID, 100, nil); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("deleted apply: %v", err)
	}
	q.Generation = 100
	if _, err := m.Execute(ctx, "create", q); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatalf("deleted backup: %v", err)
	}
	other := "host_" + strings.Repeat("e", 24)
	if err := m.PrepareDelete(q.Username, other, 101); !errors.Is(err, ErrOwnershipViolation) {
		t.Fatal("account takeover")
	}
	l, err := m.load(q.Username)
	if err != nil || !l.Deleting || len(l.Records) != 0 {
		t.Fatalf("minimal permanent fence: %+v %v", l, err)
	}
}
func TestDatabaseBackupCorruptAndInterruptedRestore(t *testing.T) {
	for _, mode := range []string{"corrupt", "nonempty", "interrupted", "existing"} {
		t.Run(mode, func(t *testing.T) {
			m, f, q := backupFixture(t, "mariadb")
			ctx := context.Background()
			if _, err := m.Execute(ctx, "create", q); err != nil {
				t.Fatal(err)
			}
			clone := backupClone(t, m, q)
			switch mode {
			case "corrupt":
				if err := os.WriteFile(m.archive(q.Username, q.BackupID), []byte("corrupt"), 0600); err != nil {
					t.Fatal(err)
				}
			case "nonempty":
				f.nonempty = true
			case "interrupted":
				f.failRestore = true
			case "existing":
				l, _ := m.load(q.Username)
				l.Fresh = nil
				if err := m.save(q.Username, l); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := m.Execute(ctx, "restore", clone); err == nil {
				t.Fatal("unsafe restore accepted")
			}
			if mode == "interrupted" {
				f.failRestore = false
				if _, err := m.Execute(ctx, "restore", clone); err == nil || f.imports != 1 {
					t.Fatalf("uncertain restore replayed: %v count=%d", err, f.imports)
				}
			} else if f.imports != 0 {
				t.Fatal("import reached unsafe target")
			}
		})
	}
}
func TestDatabaseBackupPublicationLimitsAndClaims(t *testing.T) {
	m, f, q := backupFixture(t, "postgresql")
	ctx := context.Background()
	m.capacity = func(string) error { return errBackup }
	if _, err := m.Execute(ctx, "create", q); err == nil || f.dumps != 0 {
		t.Fatal("reserve bypass")
	}
	m.capacity = func(string) error { return nil }
	f.failDump = true
	if _, err := m.Execute(ctx, "create", q); err == nil {
		t.Fatal("dump error ignored")
	}
	if _, err := os.Stat(m.archive(q.Username, q.BackupID)); !os.IsNotExist(err) {
		t.Fatal("partial published")
	}
	entries, _ := os.ReadDir(m.Root)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".dump-") {
			t.Fatal("temp leaked")
		}
	}
	f.failDump = false
	f.dump = func(w io.Writer) error {
		chunk := make([]byte, 1<<20)
		for i := 0; i < 65; i++ {
			if _, err := w.Write(chunk); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := m.Execute(ctx, "create", q); err == nil {
		t.Fatal("64 MiB bypass")
	}
	f.dump = nil
	if _, err := m.Execute(ctx, "create", q); err != nil {
		t.Fatal(err)
	}
	different := q
	different.Name = "other"
	if _, err := m.Execute(ctx, "create", different); err == nil {
		t.Fatal("claim changed")
	}
	wrong := q
	wrong.AccountID = "host_" + strings.Repeat("f", 24)
	if _, err := m.Execute(ctx, "create", wrong); err == nil {
		t.Fatal("foreign account accepted")
	}
}
func TestDatabaseBackupStorageSymlinkRejection(t *testing.T) {
	m, _, q := backupFixture(t, "postgresql")
	if _, err := m.Execute(context.Background(), "create", q); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "external")
	if err := os.WriteFile(external, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := m.archive(q.Username, q.BackupID)
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, archive); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := m.Execute(context.Background(), "create", q); err == nil {
		t.Fatal("archive symlink accepted")
	}
	q.Generation++
	if _, err := m.Execute(context.Background(), "delete", q); err == nil {
		t.Fatal("delete followed symlink")
	}
	b, _ := os.ReadFile(external)
	if string(b) != "untouched" {
		t.Fatal("external file modified")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(m.Root, link); err != nil {
		t.Fatal(err)
	}
	m.Root = filepath.Join(link, "child")
	if _, err := m.load(q.Username); err == nil {
		t.Fatal("symlink ancestor accepted")
	}
}
func TestDatabaseBackupNativeCommandsAndScope(t *testing.T) {
	for _, engine := range []string{"postgresql", "mariadb"} {
		t.Run(engine, func(t *testing.T) {
			q := DatabaseBackupRequest{Username: "alice", Name: "source", Engine: engine}
			dumpCalled, restoreCalled := false, false
			e := nativeBackupExecutor{run: func(ctx context.Context, got DatabaseBackupRequest, binary string, args []string, in io.Reader, out io.Writer) error {
				joined := strings.Join(args, " ")
				if got != q || strings.Contains(joined, "--user=root") || strings.Contains(joined, "-U postgres") {
					t.Fatal("wrong tenant identity")
				}
				if strings.HasSuffix(binary, "psql") || (strings.HasSuffix(binary, "mariadb") && in == nil) {
					sql := args[len(args)-1]
					if strings.Contains(sql, "ORDER BY") {
						io.WriteString(out, "items\n")
					} else {
						io.WriteString(out, "0\n")
					}
					return nil
				}
				if strings.Contains(binary, "dump") {
					dumpCalled = true
					for _, required := range []string{"hp_alice", "hn_alice_source"} {
						if !strings.Contains(joined, required) {
							t.Fatalf("missing %s", required)
						}
					}
					if engine == "postgresql" {
						for _, flag := range []string{"--compress=0", "--format=custom", "--no-owner", "--no-acl", `--table=public."items"`} {
							if !strings.Contains(joined, flag) {
								t.Fatalf("missing %s: %s", flag, joined)
							}
						}
					} else {
						for _, flag := range []string{"--single-transaction", "--hex-blob", "--skip-triggers", "--skip-routines", "--skip-events", "--no-create-db", "--max-allowed-packet=16M"} {
							if !strings.Contains(joined, flag) {
								t.Fatal(flag)
							}
						}
					}
					io.WriteString(out, "dump")
					return nil
				}
				restoreCalled = true
				if in == nil {
					t.Fatal("archive fd not supplied")
				}
				if engine == "postgresql" {
					if !strings.Contains(joined, "--single-transaction") || !strings.Contains(joined, "--no-owner") {
						t.Fatal(joined)
					}
				} else if !strings.Contains(joined, "--binary-mode") || !strings.Contains(joined, "--local-infile=0") || !strings.Contains(joined, "max_statement_time=20") {
					t.Fatal(joined)
				}
				return nil
			}}
			if err := e.Dump(context.Background(), q, io.Discard); err != nil || !dumpCalled {
				t.Fatalf("dump %v", err)
			}
			if err := e.Restore(context.Background(), q, strings.NewReader("CREATE TABLE `items` (`id` int);\n")); err != nil || !restoreCalled {
				t.Fatalf("restore %v", err)
			}
			rejected := nativeBackupExecutor{run: func(_ context.Context, _ DatabaseBackupRequest, _ string, _ []string, _ io.Reader, w io.Writer) error {
				io.WriteString(w, "1")
				return nil
			}}
			if err := rejected.Dump(context.Background(), q, io.Discard); err == nil {
				t.Fatal("unsupported objects omitted")
			}
		})
	}
}
func TestDatabaseBackupMariaParser(t *testing.T) {
	good := "/*M!999999\\- enable the sandbox mode */\n/*!40101 SET NAMES utf8mb4 */;\nCREATE TABLE `items` (`value` text);\nINSERT INTO `items` VALUES ('/*!50000 USE other */ /*M!100000 CREATE DATABASE x */ USE other; \\\\! shell; DELIMITER');\n"
	for _, ending := range []string{" \n", "\r\n", " \r\n"} {
		if _, err := backupMariaInput(strings.NewReader(strings.Replace(good, "\n", ending, 1))); err != nil {
			t.Fatal("fixed MariaDB sandbox header whitespace rejected", err)
		}
	}
	if _, err := backupMariaInput(strings.NewReader(good)); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"USE other;", "/*!50000 USE other */;", "/*M!100000 CREATE DATABASE evil */;", "/*!40101 SET @x=1; USE other */;", "/*M!100000 SET @x=1; SELECT 1 INTO OUTFILE '/tmp/x' */;", "/*!40101 SET @x=1; \\! id */;", "CREATE DATABASE other;", "DELIMITER $$", "\\! id", "LOAD DATA LOCAL INFILE '/etc/passwd';", "INSERT INTO `x` VALUES ('unterminated);", "/*unterminated", strings.Repeat("x", (16<<20)+1)} {
		if _, err := backupMariaInput(strings.NewReader(s)); err == nil {
			t.Fatalf("unsafe SQL accepted: %.60s", s)
		}
	}
}
func TestDatabaseBackupEndpointDefaults(t *testing.T) {
	if DefaultMutationTimeout != 25*time.Second || NewHTTPServer(nil).WriteTimeout != 30*time.Second {
		t.Fatal("HTTP process bounds changed")
	}
	r, err := NewReconciler(ReconcilerConfig{ManagedRoot: t.TempDir(), NginxDir: t.TempDir(), SystemdDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(r)
	for _, tc := range []struct {
		method, path, body string
		code               int
	}{{"GET", "create", "", 405}, {"POST", "upload", "{}", 404}, {"POST", "create", `{"username":"alice","sql":"DROP DATABASE"}`, 400}, {"POST", "create", `{}`, 400}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "/v1/database-backups/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestDatabaseBackupOrphanPublicationAndMissingSourceManifest(t *testing.T) {
	m, f, q := backupFixture(t, "mariadb")
	ctx := context.Background()
	r, err := m.Execute(ctx, "create", q)
	if err != nil {
		t.Fatal(err)
	}
	l, err := m.load(q.Username)
	if err != nil {
		t.Fatal(err)
	}
	// Publication was fsynced but the final ledger update was lost.
	l.Records[q.BackupID] = backupRecord{Request: q}
	if err = m.save(q.Username, l); err != nil {
		t.Fatal(err)
	}
	f.failDump = true
	recovered, err := m.Execute(ctx, "create", q)
	if err != nil || recovered != r || f.dumps != 1 {
		t.Fatalf("orphan replaced: %+v %v", recovered, err)
	}
	if err = m.Databases.Store.Remove(q.Username); err != nil {
		t.Fatal(err)
	}
	q.Generation++
	if _, err = m.Execute(ctx, "delete", q); err != nil {
		t.Fatalf("delete after last source manifest removal: %v", err)
	}
}

func TestDatabaseBackupRecordAndAccountCaps(t *testing.T) {
	m, f, q := backupFixture(t, "postgresql")
	ctx := context.Background()
	if _, err := m.Execute(ctx, "create", q); err != nil {
		t.Fatal(err)
	}
	l, _ := m.load(q.Username)
	for i := 0; i < 39; i++ {
		id := fmt.Sprintf("bkp_%024x", i)
		other := q
		other.BackupID = id
		l.Records[id] = backupRecord{Request: other, Deleted: true}
	}
	if err := m.save(q.Username, l); err != nil {
		t.Fatal(err)
	}
	q.Generation++
	q.BackupID = "bkp_" + strings.Repeat("f", 24)
	if _, err := m.Execute(ctx, "create", q); err == nil || f.dumps != 1 {
		t.Fatal("history cap bypass")
	}
	// Reserve the worst-case next archive before launching any dump process.
	l, _ = m.load(q.Username)
	l.Records = map[string]backupRecord{}
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("bkp_%024x", i)
		other := q
		other.BackupID = id
		l.Records[id] = backupRecord{Request: other, Result: DatabaseBackupResult{Status: "ready", ID: id, Engine: q.Engine, SizeBytes: MaxDatabaseBackupBytes, SHA256: strings.Repeat("a", 64)}}
	}
	if err := m.save(q.Username, l); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Execute(ctx, "create", q); err == nil || f.dumps != 1 {
		t.Fatal("account cap bypass")
	}
}

func TestDatabaseBackupRestoreReserveBeforeImport(t *testing.T) {
	m, executor, q := backupFixture(t, "postgresql")
	if _, err := m.Execute(context.Background(), "create", q); err != nil {
		t.Fatal(err)
	}
	clone := backupClone(t, m, q)
	m.capacity = func(string) error { return errBackup }
	if _, err := m.Execute(context.Background(), "restore", clone); err == nil {
		t.Fatal("restore ignored unavailable space reserve")
	}
	if executor.imports != 0 || executor.empties != 0 {
		t.Fatal("restore touched target before space reserve check")
	}
}
