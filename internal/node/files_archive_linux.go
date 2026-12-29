//go:build linux

package node

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"syscall"
	"unicode"
)

const maxArchiveEntries = 1000

type archiveEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size uint64 `json:"size"`
}

type archivePlan struct {
	entries []archiveEntry
	files   []*zip.File
	// nodes includes synthesized directories, unlike entries (explicit only).
	nodes map[string]bool
	total int64
}

func archiveInvalid() error { return fileFailure(400, "invalid_request") }

// Bound archive/zip's upfront allocation independently of the EOCD entry count.
// Only conventional, single-disk ZIPs are needed within these byte caps. Require
// an exact central-directory extent, with no ZIP64 records or offset correction.
func preflightArchive(data []byte) (int, error) {
	if len(data) > MaxFileBytes {
		return 0, fileFailure(413, "too_large")
	}
	end := -1
	for i := len(data) - 22; i >= max(0, len(data)-22-65535); i-- {
		if binary.LittleEndian.Uint32(data[i:]) == 0x06054b50 && i+22+int(binary.LittleEndian.Uint16(data[i+20:])) == len(data) {
			end = i
			break
		}
	}
	if end < 0 {
		return 0, archiveInvalid()
	}
	u16 := func(i int) int { return int(binary.LittleEndian.Uint16(data[i:])) }
	u32 := func(i int) uint64 { return uint64(binary.LittleEndian.Uint32(data[i:])) }
	if u16(end+4) != 0 || u16(end+6) != 0 || u16(end+8) != u16(end+10) || u16(end+10) == 0xffff {
		return 0, archiveInvalid()
	}
	start, size := u32(end+16), u32(end+12)
	if start == 0xffffffff || size == 0xffffffff || start+size != uint64(end) {
		return 0, archiveInvalid()
	}
	type extent struct{ start, end uint64 }
	ranges := []extent{}
	pos, count := int(start), 0
	for pos < end {
		if end-pos < 46 || u32(pos) != 0x02014b50 {
			return 0, archiveInvalid()
		}
		count++
		if count > maxArchiveEntries {
			return 0, fileFailure(413, "too_large")
		}
		nameLen, extraLen, commentLen := u16(pos+28), u16(pos+30), u16(pos+32)
		next := pos + 46 + nameLen + extraLen + commentLen
		if next > end || nameLen == 0 || u16(pos+34) != 0 || u32(pos+20) == 0xffffffff || u32(pos+24) == 0xffffffff || u32(pos+42) == 0xffffffff {
			return 0, archiveInvalid()
		}
		if !archiveExtraSafe(data[pos+46+nameLen : pos+46+nameLen+extraLen]) {
			return 0, archiveInvalid()
		}
		local := u32(pos + 42)
		if local+30 > start {
			return 0, archiveInvalid()
		}
		lp := int(local)
		if u32(lp) != 0x04034b50 || u16(lp+6) != u16(pos+8) || u16(lp+8) != u16(pos+10) {
			return 0, archiveInvalid()
		}
		ln, le := u16(lp+26), u16(lp+28)
		dataStart := lp + 30 + ln + le
		if uint64(dataStart) > start || ln != nameLen || !bytes.Equal(data[lp+30:lp+30+ln], data[pos+46:pos+46+nameLen]) || !archiveExtraSafe(data[lp+30+ln:dataStart]) {
			return 0, archiveInvalid()
		}
		if uint64(dataStart)+u32(pos+20) > start {
			return 0, archiveInvalid()
		}
		ranges = append(ranges, extent{local, uint64(dataStart) + u32(pos+20)})
		// Without a data descriptor, the local sizes and CRC must agree too.
		if u16(lp+6)&8 == 0 && (u32(lp+14) != u32(pos+16) || u32(lp+18) != u32(pos+20) || u32(lp+22) != u32(pos+24)) {
			return 0, archiveInvalid()
		}
		pos = next
	}
	if pos != end || count != u16(end+10) {
		return 0, archiveInvalid()
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].start < ranges[j].start })
	for i := 1; i < len(ranges); i++ {
		if ranges[i].start < ranges[i-1].end {
			return 0, archiveInvalid()
		}
	}
	return int(start), nil
}

func archiveExtraSafe(extra []byte) bool {
	for len(extra) > 0 {
		if len(extra) < 4 {
			return false
		}
		id, n := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		// Reject ZIP64 and legacy Unix/ASi link metadata. UID/time fields are
		// harmless and ignored; no archive attributes are restored to disk.
		if n > len(extra)-4 || id == 0x0001 || id == 0x000d || id == 0x756e {
			return false
		}
		extra = extra[4+n:]
	}
	return true
}

func archiveSafePath(name string) error {
	if err := validateFilePath(name, false); err != nil {
		return err
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fileFailure(400, "invalid_path")
		}
	}
	return nil
}

// Always consume through EOF, not just the declared length: zip's reader checks
// actual size and CRC at EOF. The extra byte also bounds dishonest headers.
func consumeArchiveEntry(f *zip.File, dst io.Writer, remaining int64) (int64, error) {
	// File.Open otherwise substitutes a directory reader for trailing-slash
	// names, skipping the compressed stream and its CRC. Copy only the header
	// name; the reader still refers to the exact same archive bytes.
	checked := *f
	checked.Name = strings.TrimSuffix(checked.Name, "/")
	r, err := checked.Open()
	if err != nil {
		return 0, archiveInvalid()
	}
	limit := min(int64(MaxFileBytes), remaining)
	n, readErr := io.Copy(dst, io.LimitReader(r, limit+1))
	closeErr := r.Close()
	if n > limit {
		return n, fileFailure(413, "too_large")
	}
	if readErr != nil || closeErr != nil || uint64(n) != f.UncompressedSize64 {
		return n, archiveInvalid()
	}
	return n, nil
}

// This does no filesystem writes. Preview uses exactly the same validation and
// bounded decompression as extraction, including empty directory CRCs.
func inspectArchive(data []byte) (*archivePlan, error) {
	central, err := preflightArchive(data)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, archiveInvalid()
	}
	if len(z.File) > maxArchiveEntries {
		return nil, fileFailure(413, "too_large")
	}
	// Prevent many entries reusing the same compressed bytes. The preflight
	// also checks disjoint local headers, so headers cannot be payloads.
	type extent struct{ start, end int64 }
	ranges := make([]extent, 0, len(z.File))
	var compressed uint64
	for _, f := range z.File {
		offset, err := f.DataOffset()
		if err != nil || offset < 0 || offset > int64(central) || f.CompressedSize64 > uint64(int64(central)-offset) {
			return nil, archiveInvalid()
		}
		compressed += f.CompressedSize64
		if compressed > uint64(len(data)) {
			return nil, archiveInvalid()
		}
		ranges = append(ranges, extent{offset, offset + int64(f.CompressedSize64)})
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].start < ranges[j].start })
	for i := 1; i < len(ranges); i++ {
		if ranges[i].start < ranges[i-1].end {
			return nil, archiveInvalid()
		}
	}
	p := &archivePlan{entries: []archiveEntry{}, nodes: map[string]bool{}}
	explicit := map[string]bool{}
	children := map[string]int{}
	addNode := func(name string, dir bool) error {
		if old, exists := p.nodes[name]; exists {
			if old != dir {
				return archiveInvalid()
			}
			return nil
		}
		p.nodes[name] = dir
		parent := path.Dir(name)
		children[parent]++
		if children[parent] > MaxDirectoryFileEntries || len(p.nodes)+1 > MaxAccountFileEntries {
			return fileFailure(413, "too_large")
		}
		return nil
	}
	for _, f := range z.File {
		dir := strings.HasSuffix(f.Name, "/")
		name := f.Name
		if dir {
			name = strings.TrimSuffix(name, "/")
		}
		if err = archiveSafePath(name); err != nil {
			return nil, err
		}
		if explicit[name] {
			return nil, archiveInvalid()
		}
		explicit[name] = true
		mode := f.Mode()
		if (dir && !mode.IsDir()) || (!dir && !mode.IsRegular()) || mode&(os.ModeSymlink|os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return nil, archiveInvalid()
		}
		// Encryption and alternate compression methods are never delegated to
		// external programs. Only the two stdlib methods are accepted.
		if f.Flags&0x2041 != 0 || (f.Method != zip.Store && f.Method != zip.Deflate) {
			return nil, archiveInvalid()
		}
		if dir && f.UncompressedSize64 != 0 {
			return nil, archiveInvalid()
		}
		if f.UncompressedSize64 > MaxFileBytes || f.UncompressedSize64 > uint64(MaxAccountFileBytes-p.total) {
			return nil, fileFailure(413, "too_large")
		}
		parts := strings.Split(name, "/")
		for i := 1; i < len(parts); i++ {
			if err = addNode(strings.Join(parts[:i], "/"), true); err != nil {
				return nil, err
			}
		}
		if err = addNode(name, dir); err != nil {
			return nil, err
		}
		n, err := consumeArchiveEntry(f, io.Discard, MaxAccountFileBytes-p.total)
		if err != nil {
			return nil, err
		}
		if dir && n != 0 {
			return nil, archiveInvalid()
		}
		kind := "file"
		if dir {
			kind = "directory"
		} else {
			p.total += n
		}
		p.entries = append(p.entries, archiveEntry{Path: name, Type: kind, Size: uint64(n)})
		p.files = append(p.files, f)
	}
	return p, nil
}

func readArchiveSource(parent *os.Root, name, version string, uid uint32) ([]byte, error) {
	before, err := checkTransferSource(parent, name, version, uid)
	if err != nil {
		return nil, err
	}
	if before.IsDir() {
		return nil, archiveInvalid()
	}
	data, _, err := readOwnedFile(parent, name, uid)
	if err != nil {
		return nil, err
	}
	if _, err = checkTransferSource(parent, name, version, uid); err != nil {
		return nil, err
	}
	return data, nil
}

func archiveStageName() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return ".hosting-native-archive-" + hex.EncodeToString(random[:]), nil
}

func archiveTarget(area *os.Root, destination string, uid uint32) (*os.Root, error) {
	if err := archiveSafePath(destination); err != nil {
		return nil, err
	}
	target, err := openFileDirectory(area, path.Dir(destination), uid)
	if err != nil {
		return nil, err
	}
	if _, err = target.Lstat(path.Base(destination)); err == nil {
		err = fileFailure(409, "conflict")
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil {
		_, err = fileDirectoryEntries(target, MaxDirectoryFileEntries-1)
	}
	if err != nil {
		target.Close()
		return nil, fileNativeError(err)
	}
	return target, nil
}

func archiveTenantFile(account, area, source *os.Root, name string, req FileRequest, uid uint32) (FileReply, error) {
	if req.Operation == "compress" {
		return compressTenantArchive(account, area, source, name, req, uid)
	}
	data, err := readArchiveSource(source, name, req.ExpectedVersion, uid)
	if err != nil {
		return FileReply{}, err
	}
	plan, err := inspectArchive(data)
	if err != nil {
		return FileReply{}, err
	}
	if req.Operation == "archive_list" {
		return fileJSON(200, map[string]any{"area": req.Area, "path": req.Path, "version": req.ExpectedVersion, "format": "zip", "entries": plan.entries, "total_bytes": plan.total}), nil
	}
	if err = extractTenantArchive(account, area, plan, req.Destination, uid); err != nil {
		return FileReply{}, err
	}
	return archiveSuccess("extracted", req), nil
}

func archiveSuccess(status string, req FileRequest) FileReply {
	return fileJSON(200, map[string]string{"status": status, "area": req.Area, "path": req.Path, "destination": req.Destination})
}

func extractTenantArchive(account, area *os.Root, plan *archivePlan, destination string, uid uint32) error {
	target, err := archiveTarget(area, destination, uid)
	if err != nil {
		return err
	}
	defer target.Close()
	budget, err := accountFileBudget(account, uid)
	if err != nil {
		return err
	}
	if budget.entries+1+len(plan.nodes) > MaxAccountFileEntries || budget.bytes+plan.total > MaxAccountFileBytes {
		return fileFailure(413, "too_large")
	}
	dirs := []string{}
	for name, dir := range plan.nodes {
		if err = archiveSafePath(destination + "/" + name); err != nil {
			return err
		}
		if dir {
			dirs = append(dirs, name)
		}
	}
	sort.Strings(dirs) // Parents sort before their children.
	temp, err := archiveStageName()
	if err != nil {
		return err
	}
	if err = target.Mkdir(temp, 0o700); err != nil {
		return fileNativeError(err)
	}
	// Root.RemoveAll does not follow symlinks. SIGKILL can leave this hidden
	// staging directory behind; this workflow has no recovery journal.
	defer target.RemoveAll(temp)
	stage, err := openFileDirectory(target, temp, uid)
	if err != nil {
		return err
	}
	defer stage.Close()
	for _, name := range dirs {
		parent, err := openFileDirectory(stage, path.Dir(name), uid)
		if err != nil {
			return err
		}
		err = parent.Mkdir(path.Base(name), 0o755)
		if err == nil {
			var dir *os.Root
			dir, err = openFileDirectory(parent, path.Base(name), uid)
			if err == nil {
				var f *os.File
				f, err = dir.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
				if err == nil {
					err = f.Chmod(0o755)
					f.Close()
				}
				dir.Close()
			}
		}
		parent.Close()
		if err != nil {
			return fileNativeError(err)
		}
	}
	var total int64
	for i, entry := range plan.entries {
		if entry.Type == "directory" {
			continue
		}
		parent, err := openFileDirectory(stage, path.Dir(entry.Path), uid)
		if err != nil {
			return err
		}
		f, err := parent.OpenFile(path.Base(entry.Path), os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o644)
		parent.Close()
		if err != nil {
			return fileNativeError(err)
		}
		info, statErr := f.Stat()
		if statErr != nil || !ownedFileInfo(info, uid, false) {
			f.Close()
			return fileFailure(403, "forbidden")
		}
		n, err := consumeArchiveEntry(plan.files[i], f, MaxAccountFileBytes-total)
		total += n
		if err == nil {
			err = f.Chmod(0o644)
		}
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	// Chmod the anchored directory descriptor, never a possibly swapped path.
	f, err := stage.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	err = f.Chmod(0o755)
	if err == nil {
		err = f.Sync()
	}
	info, statErr := f.Stat()
	f.Close()
	if err != nil {
		return err
	}
	current, err := target.Lstat(temp)
	if err != nil || statErr != nil || !os.SameFile(info, current) || !ownedFileInfo(current, uid, true) {
		return fileFailure(409, "conflict")
	}
	if err = renameFileExclusive(target, temp, target, path.Base(destination)); err != nil {
		return err
	}
	return syncFileRoot(target)
}

type archiveOutput struct{ bytes.Buffer }

func (w *archiveOutput) Write(p []byte) (int, error) {
	if len(p) > MaxFileBytes-w.Len() {
		return 0, fileFailure(413, "too_large")
	}
	return w.Buffer.Write(p)
}

func compressArchiveTree(z *zip.Writer, parent *os.Root, name, sourcePath, archivePath string, uid uint32, budget *fileBudget) error {
	if err := archiveSafePath(sourcePath); err != nil {
		return err
	}
	if err := archiveSafePath(archivePath); err != nil {
		return err
	}
	budget.entries++
	if budget.entries > maxArchiveEntries {
		return fileFailure(413, "too_large")
	}
	before, err := parent.Lstat(name)
	if err != nil {
		return fileNativeError(err)
	}
	if !ownedFileInfo(before, uid, before.IsDir()) || before.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return fileFailure(403, "forbidden")
	}
	version := fileMetadataVersion(before)
	header := &zip.FileHeader{Name: archivePath, Method: zip.Deflate}
	header.SetMode(0o644)
	if before.IsDir() {
		header.Name += "/"
		header.Method = zip.Store
		header.SetMode(os.ModeDir | 0o755)
		if _, err = z.CreateHeader(header); err != nil {
			return err
		}
		dir, err := openFileDirectory(parent, name, uid)
		if err != nil {
			return err
		}
		defer dir.Close()
		opened, err := dir.Stat(".")
		if err != nil || fileMetadataVersion(opened) != version {
			return fileFailure(409, "conflict")
		}
		entries, err := fileDirectoryEntries(dir, min(MaxDirectoryFileEntries, maxArchiveEntries-budget.entries))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err = compressArchiveTree(z, dir, entry.Name(), sourcePath+"/"+entry.Name(), archivePath+"/"+entry.Name(), uid, budget); err != nil {
				return err
			}
		}
	} else {
		data, _, err := readOwnedFile(parent, name, uid)
		if err != nil {
			return err
		}
		budget.bytes += int64(len(data))
		if budget.bytes > MaxAccountFileBytes {
			return fileFailure(413, "too_large")
		}
		if _, err = checkTransferSource(parent, name, version, uid); err != nil {
			return err
		}
		w, err := z.CreateHeader(header)
		if err != nil {
			return err
		}
		if _, err = w.Write(data); err != nil {
			return err
		}
	}
	_, err = checkTransferSource(parent, name, version, uid)
	return err
}

func compressTenantArchive(account, area, source *os.Root, name string, req FileRequest, uid uint32) (FileReply, error) {
	return compressTenantArchives(account, area, source, []ArchiveSource{{Path: req.Path, ExpectedVersion: req.ExpectedVersion}}, req, uid)
}

func checkArchiveSources(source *os.Root, sources []ArchiveSource, uid uint32) error {
	for _, item := range sources {
		if _, err := checkTransferSource(source, path.Base(item.Path), item.ExpectedVersion, uid); err != nil {
			return err
		}
	}
	return nil
}

func compressTenantArchives(account, area, source *os.Root, sources []ArchiveSource, req FileRequest, uid uint32) (FileReply, error) {
	if err := checkArchiveSources(source, sources, uid); err != nil {
		return FileReply{}, err
	}
	target, err := archiveTarget(area, req.Destination, uid)
	if err != nil {
		return FileReply{}, err
	}
	defer target.Close()
	budget, err := accountFileBudget(account, uid)
	if err != nil {
		return FileReply{}, err
	}
	if budget.entries >= MaxAccountFileEntries {
		return FileReply{}, fileFailure(413, "too_large")
	}
	out := &archiveOutput{}
	z := zip.NewWriter(out)
	treeBudget := &fileBudget{}
	for _, item := range sources {
		// Recheck immediately before each walk, including later batch members.
		if _, err = checkTransferSource(source, path.Base(item.Path), item.ExpectedVersion, uid); err == nil {
			err = compressArchiveTree(z, source, path.Base(item.Path), item.Path, path.Base(item.Path), uid, treeBudget)
		}
		if err != nil {
			z.Close()
			return FileReply{}, err
		}
	}
	if err = z.Close(); err != nil {
		return FileReply{}, err
	}
	if budget.bytes+int64(out.Len()) > MaxAccountFileBytes {
		return FileReply{}, fileFailure(413, "too_large")
	}
	if err = checkArchiveSources(source, sources, uid); err != nil {
		return FileReply{}, err
	}
	temp, err := archiveStageName()
	if err != nil {
		return FileReply{}, err
	}
	f, err := target.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return FileReply{}, fileNativeError(err)
	}
	defer target.Remove(temp)
	_, err = f.Write(out.Bytes())
	if err == nil {
		err = f.Chmod(0o644)
	}
	if err == nil {
		err = f.Sync()
	}
	info, statErr := f.Stat()
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return FileReply{}, err
	}
	if statErr != nil || !ownedFileInfo(info, uid, false) {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	if _, err = checkTransferSource(target, temp, fileMetadataVersion(info), uid); err != nil {
		return FileReply{}, err
	}
	if err = checkArchiveSources(source, sources, uid); err != nil {
		return FileReply{}, err
	}
	if err = renameFileExclusive(target, temp, target, path.Base(req.Destination)); err != nil {
		return FileReply{}, err
	}
	if err = syncFileRoot(target); err != nil {
		return FileReply{}, err
	}
	if req.Operation == "compress_many" {
		return fileJSON(200, map[string]any{"status": "compressed", "area": req.Area, "destination": req.Destination, "sources": req.Sources}), nil
	}
	return archiveSuccess("compressed", req), nil
}
