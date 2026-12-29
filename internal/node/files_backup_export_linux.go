//go:build linux

package node

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
)

// exportTenantBackup reads the already-opened tenant area under the helper's
// tenant UID. The ZIP exists only in memory; no tenant files are created.
func exportTenantBackup(root *os.Root, req FileRequest, uid uint32) (FileReply, error) {
	if req.Operation != "backup_export" || req.Path != "" {
		return FileReply{}, archiveInvalid()
	}
	switch req.Area {
	case "public_html", "app", "private":
	default:
		return FileReply{}, archiveInvalid()
	}
	before, err := root.Stat(".")
	if err != nil {
		return FileReply{}, fileNativeError(err)
	}
	if !ownedFileInfo(before, uid, true) || before.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return FileReply{}, fileFailure(403, "forbidden")
	}
	version := fileMetadataVersion(before)
	out := &archiveOutput{}
	z := zip.NewWriter(out)
	header := &zip.FileHeader{Name: req.Area + "/", Method: zip.Store}
	header.SetMode(os.ModeDir | 0o755)
	if _, err = z.CreateHeader(header); err != nil {
		z.Close()
		return FileReply{}, err
	}
	budget := &fileBudget{entries: 1}
	entries, err := fileDirectoryEntries(root, min(MaxDirectoryFileEntries, maxArchiveEntries-budget.entries))
	if err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if err = compressArchiveTree(z, root, name, name, req.Area+"/"+name, uid, budget); err != nil {
				break
			}
		}
	}
	if err != nil {
		z.Close()
		return FileReply{}, err
	}
	if err = z.Close(); err != nil {
		return FileReply{}, err
	}
	// Detect changes to the anchored area's membership while walking, using
	// the same native metadata token and stale check as archive compression.
	if _, err = checkTransferSource(root, ".", version, uid); err != nil {
		return FileReply{}, err
	}
	sum := sha256.Sum256(out.Bytes())
	return fileJSON(200, map[string]any{
		"area": req.Area, "content_base64": base64.StdEncoding.EncodeToString(out.Bytes()),
		"sha256": hex.EncodeToString(sum[:]), "size_bytes": out.Len(),
		"entries": budget.entries, "uncompressed_bytes": budget.bytes,
	}), nil
}
