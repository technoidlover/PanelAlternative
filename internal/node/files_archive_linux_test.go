//go:build linux

package node

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

type archiveFixture struct {
	name string
	data []byte
	mode os.FileMode
}

func makeArchive(t *testing.T, entries ...archiveFixture) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, entry := range entries {
		h := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.mode != 0 {
			h.SetMode(entry.mode)
		}
		// CreateRaw permits malformed directory content for negative tests.
		if strings.HasSuffix(entry.name, "/") {
			// Even CreateRaw refuses directory payloads. Write a same-length
			// temporary name, then restore its slash in both headers below.
			h.Name = strings.TrimSuffix(entry.name, "/") + "!"
			h.Method = zip.Store
			h.UncompressedSize64 = uint64(len(entry.data))
			h.CompressedSize64 = uint64(len(entry.data))
			h.CRC32 = crc32.ChecksumIEEE(entry.data)
			w, err := z.CreateRaw(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write(entry.data); err != nil {
				t.Fatal(err)
			}
		} else {
			w, err := z.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write(entry.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	end := len(data) - 22
	pos := int(binary.LittleEndian.Uint32(data[end+16:]))
	for _, entry := range entries {
		n := int(binary.LittleEndian.Uint16(data[pos+28:]))
		if strings.HasSuffix(entry.name, "/") {
			local := int(binary.LittleEndian.Uint32(data[pos+42:]))
			data[local+30+n-1] = '/'
			data[pos+46+n-1] = '/'
		}
		pos += 46 + n + int(binary.LittleEndian.Uint16(data[pos+30:])) + int(binary.LittleEndian.Uint16(data[pos+32:]))
	}
	return data
}

func patchArchiveCentral(t *testing.T, data []byte, offset int, value uint32, short bool) []byte {
	t.Helper()
	data = bytes.Clone(data)
	i := bytes.Index(data, []byte{'P', 'K', 1, 2})
	if i < 0 {
		t.Fatal("missing central header")
	}
	if short {
		binary.LittleEndian.PutUint16(data[i+offset:], uint16(value))
	} else {
		binary.LittleEndian.PutUint32(data[i+offset:], value)
	}
	return data
}

func TestArchiveCanonicalPreviewAndRoundTrip(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	if err := os.MkdirAll(filepath.Join(area, "tree/nested/empty"), 0755); err != nil {
		t.Fatal(err)
	}
	content := []byte{0, 255, 1, 128, 'a', '\n'}
	if err := os.WriteFile(filepath.Join(area, "tree/nested/binary"), content, 0600); err != nil {
		t.Fatal(err)
	}
	compressed := tenantFileTestDo(t, home, fileTransferRequest(t, home, "compress", "tree", "tree.ZIP"))
	var response map[string]string
	if json.Unmarshal(compressed.Body, &response) != nil || response["status"] != "compressed" || response["destination"] != "tree.ZIP" {
		t.Fatal(string(compressed.Body))
	}
	req := fileTransferRequest(t, home, "archive_list", "tree.ZIP", "")
	preview := tenantFileTestDo(t, home, req)
	var result struct {
		Entries         []archiveEntry
		TotalBytes      int64 `json:"total_bytes"`
		Version, Format string
	}
	if err := json.Unmarshal(preview.Body, &result); err != nil {
		t.Fatal(err)
	}
	if result.TotalBytes != int64(len(content)) || result.Version != req.ExpectedVersion || result.Format != "zip" || len(result.Entries) != 4 {
		t.Fatal(string(preview.Body))
	}
	for _, e := range result.Entries {
		if strings.HasSuffix(e.Path, "/") || (e.Type == "directory" && e.Size != 0) {
			t.Fatal(e)
		}
	}
	extracted := tenantFileTestDo(t, home, fileTransferRequest(t, home, "extract", "tree.ZIP", "unpacked"))
	if json.Unmarshal(extracted.Body, &response) != nil || response["status"] != "extracted" || response["destination"] != "unpacked" {
		t.Fatal(string(extracted.Body))
	}
	got, err := os.ReadFile(filepath.Join(area, "unpacked/tree/nested/binary"))
	if err != nil || !bytes.Equal(got, content) {
		t.Fatal(got, err)
	}
	for _, name := range []string{"unpacked", "unpacked/tree", "unpacked/tree/nested", "unpacked/tree/nested/empty", "unpacked/tree/nested/binary"} {
		info, err := os.Lstat(filepath.Join(area, name))
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0755)
		if info.Mode().IsRegular() {
			want = 0644
		}
		if info.Mode().Perm() != want {
			t.Fatal(name, info.Mode())
		}
	}
	// A selected file also includes its basename, not its source parent path.
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "compress", "tree/nested/binary", "file.zip"))
	data, err := os.ReadFile(filepath.Join(area, "file.zip"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := inspectArchive(data)
	if err != nil || len(p.entries) != 1 || p.entries[0].Path != "binary" {
		t.Fatal(p, err)
	}
}

func TestArchiveRejectUnsafeNamesAndNodes(t *testing.T) {
	for _, name := range []string{"/absolute", "../escape", "a/../b", "a\\b", "C:evil", "a//b", "./a", "a/./b", "a//", "/", "a\x00b", "a\x7fb", "a\u0085b", string([]byte{255}), strings.Repeat("a", 256), strings.Repeat("a/", 32) + "a", strings.Repeat("abcd/", 210) + "a"} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			if _, err := inspectArchive(makeArchive(t, archiveFixture{name: name})); err == nil {
				t.Fatal("accepted unsafe name")
			}
		})
	}
	for _, entries := range [][]archiveFixture{
		{{name: "a"}, {name: "a"}}, {{name: "a/"}, {name: "a/"}}, {{name: "a"}, {name: "a/"}},
		{{name: "a"}, {name: "a/b"}}, {{name: "a/b"}, {name: "a"}},
		{{name: "link", mode: os.ModeSymlink | 0777}}, {{name: "fifo", mode: os.ModeNamedPipe | 0600}},
		{{name: "dev", mode: os.ModeDevice | 0600}}, {{name: "sock", mode: os.ModeSocket | 0600}},
		{{name: "setuid", mode: os.ModeSetuid | 0755}}, {{name: "bad/", data: []byte("content")}},
	} {
		if _, err := inspectArchive(makeArchive(t, entries...)); err == nil {
			t.Fatal("accepted unsafe entries", entries)
		}
	}
	// Explicit directories may follow their implicit creation.
	if _, err := inspectArchive(makeArchive(t, archiveFixture{name: "a/b"}, archiveFixture{name: "a/"})); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveRejectEncryptionMethodsCRCAndBombs(t *testing.T) {
	good := makeArchive(t, archiveFixture{name: "file", data: []byte("payload")})
	emptyDir := makeArchive(t, archiveFixture{name: "empty/"})
	// Keep local and central values consistent so these tests reach the
	// encryption/method and decompression checks beyond structural preflight.
	patchBoth := func(data []byte, centralOffset, localOffset int, value uint32, short bool) []byte {
		b := patchArchiveCentral(t, data, centralOffset, value, short)
		if short {
			binary.LittleEndian.PutUint16(b[localOffset:], uint16(value))
		} else {
			binary.LittleEndian.PutUint32(b[localOffset:], value)
		}
		return b
	}
	for name, data := range map[string][]byte{
		"encrypted":         patchBoth(good, 8, 6, 1, true),
		"strong_encryption": patchBoth(good, 8, 6, 0x40, true),
		"masked_headers":    patchBoth(good, 8, 6, 0x2000, true),
		"unsupported":       patchBoth(good, 10, 8, 99, true),
		"crc":               patchArchiveCentral(t, good, 16, 123, false),
		"directory_crc":     patchBoth(emptyDir, 16, 14, 123, false),
		"header_size":       patchArchiveCentral(t, good, 24, MaxFileBytes+1, false),
		"short_header":      patchArchiveCentral(t, good, 24, 1, false),
		"truncated":         good[:len(good)-10],
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := inspectArchive(data); err == nil {
				t.Fatal("accepted corrupt archive")
			}
		})
	}
	bomb := makeArchive(t, archiveFixture{name: "bomb", data: bytes.Repeat([]byte("x"), MaxFileBytes+1)})
	if _, err := inspectArchive(bomb); err == nil {
		t.Fatal("accepted oversized file")
	}
	// Lying small header must still stop and reject actual expansion.
	if _, err := inspectArchive(patchArchiveCentral(t, bomb, 24, 1, false)); err == nil {
		t.Fatal("accepted lying bomb header")
	}
	entries := []archiveFixture{}
	for i := 0; i < 5; i++ {
		entries = append(entries, archiveFixture{name: fmt.Sprint(i), data: bytes.Repeat([]byte("x"), MaxFileBytes)})
	}
	if _, err := inspectArchive(makeArchive(t, entries...)); err == nil {
		t.Fatal("accepted oversized total")
	}
	entries = nil
	for i := 0; i <= maxArchiveEntries; i++ {
		entries = append(entries, archiveFixture{name: fmt.Sprint(i)})
	}
	if _, err := inspectArchive(makeArchive(t, entries...)); err == nil {
		t.Fatal("accepted too many entries")
	}
}

func TestArchiveConflictsUnsafeSourcesAndCleanup(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	if err := os.WriteFile(filepath.Join(area, "file"), []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "compress", "file", "good.zip"))
	for _, op := range []string{"compress", "extract", "archive_list"} {
		source, dest := "good.zip", "new"
		if op == "compress" {
			source = "file"
			dest = "new.zip"
		}
		if op == "archive_list" {
			dest = ""
		}
		req := fileTransferRequest(t, home, op, source, dest)
		req.ExpectedVersion = strings.Repeat("0", 64)
		_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
		requireFileError(t, err, 409, "conflict")
		if op == "archive_list" {
			continue
		}
		collision := "good.zip"
		if op == "extract" {
			collision = "file" // Existing destination distinct from the source ZIP.
		}
		req = fileTransferRequest(t, home, op, source, collision)
		_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
		requireFileError(t, err, 409, "conflict")
	}
	for _, kind := range []string{"symlink", "hardlink", "fifo", "foreign"} {
		name := filepath.Join(area, kind)
		var err error
		switch kind {
		case "symlink":
			err = os.Symlink("file", name)
		case "hardlink":
			err = os.Link(filepath.Join(area, "file"), name)
		case "fifo":
			err = syscall.Mkfifo(name, 0600)
		case "foreign":
			err = os.WriteFile(name, []byte("x"), 0644)
			if err == nil {
				err = os.Chown(name, 65534, 65534)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range []string{"compress", "archive_list", "extract"} {
			dest := "unsafe.zip"
			if op == "archive_list" {
				dest = ""
			}
			_, err = executeTenantFiles(fileTransferRequest(t, home, op, kind, dest), home, uint32(os.Getuid()))
			requireFileError(t, err, 403, "forbidden")
		}
		if err = os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	// Mid-walk failures leave neither a published ZIP nor a staged file.
	if err := os.Mkdir(filepath.Join(area, "tree"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(area, "tree/link")); err != nil {
		t.Fatal(err)
	}
	_, err := executeTenantFiles(fileTransferRequest(t, home, "compress", "tree", "bad.zip"), home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	if err = os.WriteFile(filepath.Join(area, "bad.zip"), makeArchive(t, archiveFixture{name: "a"}, archiveFixture{name: "a/b"}), 0644); err != nil {
		t.Fatal(err)
	}
	_, err = executeTenantFiles(fileTransferRequest(t, home, "extract", "bad.zip", "bad-output"), home, uint32(os.Getuid()))
	if err == nil {
		t.Fatal("accepted invalid archive")
	}
	assertNoArchiveStaging(t, area)
	if _, err = os.Lstat(filepath.Join(area, "bad-output")); !os.IsNotExist(err) {
		t.Fatal("published invalid output", err)
	}
}

func assertNoArchiveStaging(t *testing.T, area string) {
	t.Helper()
	entries, err := os.ReadDir(area)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".hosting-native-archive-") {
			t.Fatal("staging leak", e.Name())
		}
	}
}

func TestArchiveBudgetsPathsAndReadWhileOverQuota(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	data := makeArchive(t, archiveFixture{name: "a/b/c", data: []byte("x")})
	if err := os.WriteFile(filepath.Join(area, "source.zip"), data, 0644); err != nil {
		t.Fatal(err)
	}
	// Synthesized directories and final destination root count against entries.
	for i := 0; i < MaxAccountFileEntries-4; i++ {
		// Spread existing entries across areas/directories.
		dir := filepath.Join(home, []string{"app", "private", "tmp", "public_html"}[i/1000])
		name := filepath.Join(dir, fmt.Sprintf("existing-%d", i))
		if err := os.WriteFile(name, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := executeTenantFiles(fileTransferRequest(t, home, "extract", "source.zip", "out"), home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
	assertNoArchiveStaging(t, area)
	// Preview ignores account quota, but continues to verify archive contents.
	if err = os.WriteFile(filepath.Join(home, "private", "large"), bytes.Repeat([]byte("x"), MaxAccountFileBytes+1), 0644); err != nil {
		t.Fatal(err)
	}
	tenantFileTestDo(t, home, fileTransferRequest(t, home, "archive_list", "source.zip", ""))
}

func TestArchiveFinalPathAndOutputLimits(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	deep := strings.Repeat("a/", 31) + "file"
	if err := os.WriteFile(filepath.Join(area, "deep.zip"), makeArchive(t, archiveFixture{name: deep}), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := executeTenantFiles(fileTransferRequest(t, home, "extract", "deep.zip", "out"), home, uint32(os.Getuid()))
	requireFileError(t, err, 400, "invalid_path")
	if _, err = os.Lstat(filepath.Join(area, "out")); !os.IsNotExist(err) {
		t.Fatal("published invalid final paths")
	}
	// A strict output writer rejects over-limit ZIP output immediately.
	w := &archiveOutput{}
	if _, err = w.Write(make([]byte, MaxFileBytes)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte{1}); err == nil || w.Len() != MaxFileBytes {
		t.Fatal("unbounded ZIP output")
	}
	assertNoArchiveStaging(t, area)
}

func TestArchiveCentralDirectoryPreflight(t *testing.T) {
	good := makeArchive(t, archiveFixture{name: "file", data: []byte("payload")})
	if _, err := preflightArchive(good); err != nil {
		t.Fatal(err)
	}
	end := len(good) - 22
	mutate := func(offset int, value uint32, short bool) []byte {
		b := bytes.Clone(good)
		if short {
			binary.LittleEndian.PutUint16(b[offset:], uint16(value))
		} else {
			binary.LittleEndian.PutUint32(b[offset:], value)
		}
		return b
	}
	for name, data := range map[string][]byte{
		"understated":      mutate(end+8, 0, true),
		"both_understated": func() []byte { b := mutate(end+8, 0, true); binary.LittleEndian.PutUint16(b[end+10:], 0); return b }(),
		"overstated":       func() []byte { b := mutate(end+8, 2, true); binary.LittleEndian.PutUint16(b[end+10:], 2); return b }(),
		"disk":             mutate(end+4, 1, true),
		"central_disk":     mutate(end+6, 1, true),
		"zip64_count":      mutate(end+10, 0xffff, true),
		"zip64_offset":     mutate(end+16, 0xffffffff, false),
		"zip64_size":       mutate(end+12, 0xffffffff, false),
		"bad_extent":       mutate(end+12, 1, false),
		"bad_name_length":  patchArchiveCentral(t, good, 28, 65535, true),
		"bad_extra_length": patchArchiveCentral(t, good, 30, 65535, true),
		"bad_local_offset": patchArchiveCentral(t, good, 42, uint32(end), false),
		"entry_disk":       patchArchiveCentral(t, good, 34, 1, true),
		"entry_zip64":      patchArchiveCentral(t, good, 20, 0xffffffff, false),
		"trailing_garbage": append(bytes.Clone(good), 0),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := preflightArchive(data); err == nil {
				t.Fatal("accepted malformed central directory")
			}
		})
	}
	// More than 1000 real records are rejected even when EOCD says one.
	entries := []archiveFixture{}
	for i := 0; i < 1001; i++ {
		entries = append(entries, archiveFixture{name: fmt.Sprint(i)})
	}
	many := makeArchive(t, entries...)
	e := len(many) - 22
	binary.LittleEndian.PutUint16(many[e+8:], 1)
	binary.LittleEndian.PutUint16(many[e+10:], 1)
	_, err := preflightArchive(many)
	requireFileError(t, err, 413, "too_large")
	for _, extra := range [][]byte{{1, 0, 0, 0}, {0x0d, 0, 0, 0}, {0x6e, 0x75, 0, 0}, {2, 0, 4, 0, 1}, {0}} {
		if archiveExtraSafe(extra) {
			t.Fatal("accepted unsafe extra", extra)
		}
	}
}

func TestArchiveRejectOverlappingPayloads(t *testing.T) {
	// Embed a complete local header and its payload in another stored file,
	// then point the second central record at that embedded header. Both ZIP
	// entries otherwise decode with valid CRCs and distinct safe names.
	payload := []byte("inside")
	inner := make([]byte, 30+len("inner")+len(payload))
	binary.LittleEndian.PutUint32(inner, 0x04034b50)
	binary.LittleEndian.PutUint16(inner[4:], 20)
	binary.LittleEndian.PutUint32(inner[14:], crc32.ChecksumIEEE(payload))
	binary.LittleEndian.PutUint32(inner[18:], uint32(len(payload)))
	binary.LittleEndian.PutUint32(inner[22:], uint32(len(payload)))
	binary.LittleEndian.PutUint16(inner[26:], uint16(len("inner")))
	copy(inner[30:], "inner")
	copy(inner[35:], payload)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, e := range []archiveFixture{{name: "outer", data: inner}, {name: "inner", data: payload}} {
		h := &zip.FileHeader{Name: e.name, Method: zip.Store, CRC32: crc32.ChecksumIEEE(e.data), CompressedSize64: uint64(len(e.data)), UncompressedSize64: uint64(len(e.data))}
		w, err := z.CreateRaw(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	cd := bytes.Index(data, []byte{'P', 'K', 1, 2})
	second := cd + 46 + len("outer")
	binary.LittleEndian.PutUint32(data[second+42:], uint32(30+len("outer")))
	if _, err := inspectArchive(data); err == nil {
		t.Fatal("accepted overlapping data")
	}
}

func TestArchivePreflightDoesNotPanicOnTruncation(t *testing.T) {
	data := makeArchive(t, archiveFixture{name: "a", data: []byte("test")})
	for i := 0; i < len(data); i++ {
		if _, err := inspectArchive(data[:i]); err == nil {
			t.Fatal("accepted truncation", i)
		}
	}
	for i := 0; i < len(data); i++ {
		b := bytes.Clone(data)
		b[i] ^= 0xff
		_, _ = inspectArchive(b)
	}
}

func TestArchiveStagedFailureCleanupAndExclusivePublish(t *testing.T) {
	home := tenantFileTestHome(t)
	account, err := openTenantFileRoots(home, uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	defer account.Close()
	area, err := openFileDirectory(account, "public_html", uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	defer area.Close()
	data := makeArchive(t, archiveFixture{name: "nested/file", data: []byte("payload")})
	plan, err := inspectArchive(data)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt the already-verified in-memory bytes to force the second read
	// to fail after directories/files have been staged. Production bytes are
	// private to this request and never mutated this way.
	pos, err := plan.files[0].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	data[pos] ^= 0xff
	if err = extractTenantArchive(account, area, plan, "out", uint32(os.Getuid())); err == nil {
		t.Fatal("accepted staged read failure")
	}
	if _, err = area.Lstat("out"); !os.IsNotExist(err) {
		t.Fatal("published failed stage", err)
	}
	assertNoArchiveStaging(t, filepath.Join(home, "public_html"))
	if err = area.Mkdir("stage", 0700); err != nil {
		t.Fatal(err)
	}
	if err = area.Mkdir("occupied", 0755); err != nil {
		t.Fatal(err)
	}
	err = renameFileExclusive(area, "stage", area, "occupied")
	requireFileError(t, err, 409, "conflict")
	if _, err = area.Lstat("stage"); err != nil {
		t.Fatal("exclusive rename consumed source", err)
	}
}

func TestArchiveCompressRejectsOversizedZIPAndEntryBudget(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	data := make([]byte, MaxFileBytes)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(area, "random"), data, 0644); err != nil {
		t.Fatal(err)
	}
	_, err := executeTenantFiles(fileTransferRequest(t, home, "compress", "random", "random.zip"), home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
	if _, err = os.Lstat(filepath.Join(area, "random.zip")); !os.IsNotExist(err) {
		t.Fatal("published oversized ZIP", err)
	}
	if err = os.Mkdir(filepath.Join(area, "tree"), 0755); err != nil {
		t.Fatal(err)
	}
	// The selected root is an explicit ZIP entry too, so 1000 children exceed
	// the archive cap even though the source directory itself is within cap.
	for i := 0; i < 1000; i++ {
		if err = os.WriteFile(filepath.Join(area, "tree", fmt.Sprint(i)), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	_, err = executeTenantFiles(fileTransferRequest(t, home, "compress", "tree", "tree.zip"), home, uint32(os.Getuid()))
	requireFileError(t, err, 413, "too_large")
	assertNoArchiveStaging(t, area)
}

func batchArchiveRequest(t *testing.T, home, destination string, paths ...string) FileRequest {
	t.Helper()
	req := FileRequest{Username: "alpha", Operation: "compress_many", Area: "public_html", Destination: destination}
	for _, name := range paths {
		single := fileTransferRequest(t, home, "compress", name, destination)
		req.Sources = append(req.Sources, ArchiveSource{Path: name, ExpectedVersion: single.ExpectedVersion})
	}
	return req
}

func assertNoBatchArchive(t *testing.T, area, destination string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(area, destination)); !os.IsNotExist(err) {
		t.Fatal("published failed batch", err)
	}
	assertNoArchiveStaging(t, area)
}

func TestCompressManyMixturesAndSingleCompatibility(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	if err := os.MkdirAll(filepath.Join(area, "siblings/tree/nested/empty"), 0755); err != nil {
		t.Fatal(err)
	}
	payload := []byte{0, 255, 128, 'a', 0, '\n'}
	for name, data := range map[string][]byte{"siblings/binary": payload, "siblings/zero": nil, "siblings/tree/nested/file": payload} {
		if err := os.WriteFile(filepath.Join(area, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	req := batchArchiveRequest(t, home, "mixture.zip", "siblings/zero", "siblings/tree", "siblings/binary")
	reply := tenantFileTestDo(t, home, req)
	var body map[string]json.RawMessage
	if err := json.Unmarshal(reply.Body, &body); err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(map[string]any{"status": "compressed", "area": req.Area, "destination": req.Destination, "sources": req.Sources})
	if err != nil || !bytes.Equal(reply.Body, want) || body["path"] != nil {
		t.Fatal("wrong batch response", string(reply.Body), err)
	}
	data, err := os.ReadFile(filepath.Join(area, "mixture.zip"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := inspectArchive(data)
	if err != nil || len(plan.entries) != 6 || plan.total != int64(2*len(payload)) {
		t.Fatal(plan, err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		contents, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		found[f.Name] = contents
		mode := os.FileMode(0644)
		if f.FileInfo().IsDir() {
			mode = 0755
		}
		if f.Mode().Perm() != mode {
			t.Fatal(f.Name, f.Mode())
		}
	}
	expected := map[string][]byte{"zero": {}, "tree/": {}, "tree/nested/": {}, "tree/nested/empty/": {}, "tree/nested/file": payload, "binary": payload}
	if !reflect.DeepEqual(found, expected) {
		t.Fatal("wrong ZIP members", found)
	}
	info, err := os.Lstat(filepath.Join(area, "mixture.zip"))
	if err != nil || !ownedFileInfo(info, uint32(os.Getuid()), false) || info.Mode().Perm() != 0644 {
		t.Fatal(info, err)
	}
	for i, source := range []string{"siblings/tree", "siblings/binary", "siblings/zero"} {
		singleName, batchName := fmt.Sprintf("single-%d.zip", i), fmt.Sprintf("batch-%d.zip", i)
		tenantFileTestDo(t, home, fileTransferRequest(t, home, "compress", source, singleName))
		tenantFileTestDo(t, home, batchArchiveRequest(t, home, batchName, source))
		single, err := os.ReadFile(filepath.Join(area, singleName))
		if err != nil {
			t.Fatal(err)
		}
		batch, err := os.ReadFile(filepath.Join(area, batchName))
		if err != nil || !bytes.Equal(single, batch) {
			t.Fatal("single-source ZIP differs", source, err)
		}
	}
}

func TestCompressManyStaleAnySourceAndCollision(t *testing.T) {
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	for _, name := range []string{"first", "later"} {
		if err := os.WriteFile(filepath.Join(area, name), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		req := batchArchiveRequest(t, home, "out.zip", "first", "later")
		// Mutate the actual source after obtaining its version, rather than merely
		// supplying an invalid token. Either selected member must abort the batch.
		if err := os.WriteFile(filepath.Join(area, req.Sources[i].Path), []byte("changed contents"), 0644); err != nil {
			t.Fatal(err)
		}
		_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
		requireFileError(t, err, 409, "conflict")
		assertNoBatchArchive(t, area, "out.zip")
	}
	sentinel := []byte("existing archive")
	if err := os.WriteFile(filepath.Join(area, "out.zip"), sentinel, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := executeTenantFiles(batchArchiveRequest(t, home, "out.zip", "first", "later"), home, uint32(os.Getuid()))
	requireFileError(t, err, 409, "conflict")
	got, err := os.ReadFile(filepath.Join(area, "out.zip"))
	if err != nil || !bytes.Equal(got, sentinel) {
		t.Fatal("overwrote destination", err)
	}
	assertNoArchiveStaging(t, area)
	if err := os.Remove(filepath.Join(area, "out.zip")); err != nil {
		t.Fatal(err)
	}
	_, err = executeTenantFiles(batchArchiveRequest(t, home, "missing/out.zip", "first", "later"), home, uint32(os.Getuid()))
	requireFileError(t, err, 404, "not_found")
	assertNoBatchArchive(t, area, "missing/out.zip")
}

func TestCompressManyUnsafeLaterMembersAndParents(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "fifo", "foreign", "setuid", "unsafe name"} {
		t.Run(kind, func(t *testing.T) {
			home := tenantFileTestHome(t)
			area := filepath.Join(home, "public_html")
			if err := os.WriteFile(filepath.Join(area, "first"), []byte("safe"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(area, "later"), 0755); err != nil {
				t.Fatal(err)
			}
			member := filepath.Join(area, "later/member")
			var err error
			switch kind {
			case "symlink":
				err = os.Symlink("/etc/passwd", member)
			case "hardlink":
				other := filepath.Join(home, "private/other")
				if err = os.WriteFile(other, []byte("linked"), 0644); err == nil {
					err = os.Link(other, member)
				}
			case "fifo":
				err = syscall.Mkfifo(member, 0600)
			case "foreign":
				if err = os.WriteFile(member, []byte("foreign"), 0644); err == nil {
					err = os.Chown(member, 65534, 65534)
				}
			case "setuid":
				if err = os.WriteFile(member, []byte("special mode"), 0644); err == nil {
					err = os.Chmod(member, os.ModeSetuid|0755)
				}
			case "unsafe name":
				err = os.WriteFile(filepath.Join(area, "later/bad\nname"), nil, 0644)
			}
			if err != nil {
				t.Fatal(err)
			}
			_, err = executeTenantFiles(batchArchiveRequest(t, home, "out.zip", "first", "later"), home, uint32(os.Getuid()))
			if kind == "unsafe name" {
				requireFileError(t, err, 400, "invalid_path")
			} else {
				requireFileError(t, err, 403, "forbidden")
			}
			assertNoBatchArchive(t, area, "out.zip")
		})
	}
	home := tenantFileTestHome(t)
	area := filepath.Join(home, "public_html")
	if err := os.WriteFile(filepath.Join(area, "file"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".", filepath.Join(area, "linked")); err != nil {
		t.Fatal(err)
	}
	req := batchArchiveRequest(t, home, "out.zip", "file")
	req.Sources[0].Path = "linked/file"
	_, err := executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	req.Sources[0].Path = "file"
	req.Destination = "linked/out.zip"
	_, err = executeTenantFiles(req, home, uint32(os.Getuid()))
	requireFileError(t, err, 403, "forbidden")
	assertNoBatchArchive(t, area, "out.zip")
}

func TestCompressManyCombinedBudgets(t *testing.T) {
	t.Run("entries", func(t *testing.T) {
		home := tenantFileTestHome(t)
		area := filepath.Join(home, "public_html")
		for _, dir := range []string{"one", "two"} {
			if err := os.Mkdir(filepath.Join(area, dir), 0755); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 499; i++ {
				if err := os.WriteFile(filepath.Join(area, dir, fmt.Sprint(i)), nil, 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
		// Each tree is valid alone; together they exactly fill the shared limit.
		tenantFileTestDo(t, home, batchArchiveRequest(t, home, "limit.zip", "one", "two"))
		if err := os.WriteFile(filepath.Join(area, "two/extra"), nil, 0644); err != nil {
			t.Fatal(err)
		}
		_, err := executeTenantFiles(batchArchiveRequest(t, home, "over.zip", "one", "two"), home, uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
		assertNoBatchArchive(t, area, "over.zip")
	})
	t.Run("account entries", func(t *testing.T) {
		home := tenantFileTestHome(t)
		area := filepath.Join(home, "public_html")
		if err := os.Mkdir(filepath.Join(area, "siblings"), 0755); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{"app", "private", "tmp", "public_html/siblings"} {
			count := 1000
			if dir == "public_html/siblings" {
				count = 999
			}
			for i := 0; i < count; i++ {
				if err := os.WriteFile(filepath.Join(home, dir, fmt.Sprint(i)), nil, 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
		// The destination directory has room, but the whole account has 4000
		// entries, including the siblings directory. A ZIP would exceed the cap.
		_, err := executeTenantFiles(batchArchiveRequest(t, home, "out.zip", "siblings/0", "siblings/1"), home, uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
		assertNoBatchArchive(t, area, "out.zip")
	})
	t.Run("combined output", func(t *testing.T) {
		home := tenantFileTestHome(t)
		area := filepath.Join(home, "public_html")
		for _, name := range []string{"one", "two"} {
			data := make([]byte, MaxFileBytes/2)
			if _, err := rand.Read(data); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(area, name), data, 0644); err != nil {
				t.Fatal(err)
			}
			tenantFileTestDo(t, home, batchArchiveRequest(t, home, name+".zip", name))
		}
		_, err := executeTenantFiles(batchArchiveRequest(t, home, "out.zip", "one", "two"), home, uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
		assertNoBatchArchive(t, area, "out.zip")
	})
	t.Run("file size", func(t *testing.T) {
		home := tenantFileTestHome(t)
		area := filepath.Join(home, "public_html")
		for name, size := range map[string]int{"one": 1, "two": MaxFileBytes + 1} {
			if err := os.WriteFile(filepath.Join(area, name), bytes.Repeat([]byte("x"), size), 0644); err != nil {
				t.Fatal(err)
			}
		}
		_, err := executeTenantFiles(batchArchiveRequest(t, home, "out.zip", "one", "two"), home, uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
		assertNoBatchArchive(t, area, "out.zip")
	})
	t.Run("account plus output", func(t *testing.T) {
		home := tenantFileTestHome(t)
		area := filepath.Join(home, "public_html")
		for i := 0; i < 4; i++ {
			if err := os.WriteFile(filepath.Join(area, fmt.Sprint(i)), bytes.Repeat([]byte("x"), MaxFileBytes), 0644); err != nil {
				t.Fatal(err)
			}
		}
		_, err := executeTenantFiles(batchArchiveRequest(t, home, "out.zip", "0", "1", "2", "3"), home, uint32(os.Getuid()))
		requireFileError(t, err, 413, "too_large")
		assertNoBatchArchive(t, area, "out.zip")
	})
	t.Run("source bytes shared", func(t *testing.T) {
		// Exercise the walker budget directly: the account scan rejects this same
		// input earlier in the public operation because sources already exceed 32M.
		home := tenantFileTestHome(t)
		area, err := os.OpenRoot(filepath.Join(home, "public_html"))
		if err != nil {
			t.Fatal(err)
		}
		defer area.Close()
		z := zip.NewWriter(&archiveOutput{})
		defer z.Close()
		budget := &fileBudget{}
		for i := 0; i < 5; i++ {
			name := fmt.Sprint(i)
			if err := area.WriteFile(name, bytes.Repeat([]byte("x"), MaxFileBytes), 0644); err != nil {
				t.Fatal(err)
			}
			err := compressArchiveTree(z, area, name, name, name, uint32(os.Getuid()), budget)
			if i < 4 && err != nil {
				t.Fatal(err)
			}
			if i == 4 {
				requireFileError(t, err, 413, "too_large")
			}
		}
	})
}
