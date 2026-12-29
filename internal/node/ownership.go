package node

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// ReadAndVerifyOwnershipMarker verifies that accountDir is a real directory containing
// a valid non-symlink ownership marker matching username and its namespaced Linux user.
func ReadAndVerifyOwnershipMarker(accountDir, username string) (*OwnershipMarker, error) {
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}

	dirInfo, dirExists, err := EnsureNoSymlink(accountDir)
	if err != nil {
		return nil, err
	}
	if !dirExists {
		return nil, fmt.Errorf("%w: account directory missing", ErrOwnershipViolation)
	}
	if !dirInfo.IsDir() {
		return nil, fmt.Errorf("%w: account path is not a directory", ErrOwnershipViolation)
	}

	markerPath := filepath.Join(accountDir, OwnershipMarkerFile)
	return readOwnershipRecord(markerPath, accountDir, username)
}

func readOwnershipRecord(markerPath, accountDir, username string) (*OwnershipMarker, error) {
	markerInfo, markerExists, err := EnsureNoSymlink(markerPath)
	if err != nil {
		return nil, err
	}
	if !markerExists {
		return nil, fmt.Errorf("%w: ownership marker missing", ErrOwnershipViolation)
	}
	if !markerInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: ownership marker is not a regular file", ErrOwnershipViolation)
	}

	raw, err := os.ReadFile(markerPath)
	if err != nil {
		return nil, fmt.Errorf("%w: unable to read ownership marker: %v", ErrOwnershipViolation, err)
	}

	var marker OwnershipMarker
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&marker); err != nil {
		return nil, fmt.Errorf("%w: invalid ownership marker", ErrOwnershipViolation)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("%w: trailing data in ownership marker", ErrOwnershipViolation)
	}

	if marker.ManagedBy != OwnershipManagedBy ||
		marker.Username != username ||
		marker.LinuxUser != LinuxUsername(username) ||
		filepath.Clean(marker.AccountDir) != filepath.Clean(accountDir) {
		return nil, fmt.Errorf("%w: ownership marker does not match account", ErrOwnershipViolation)
	}
	return &marker, nil
}

// WriteOwnershipMarkerAtomic writes the platform ownership marker inside accountDir.
func WriteOwnershipMarkerAtomic(accountDir, username, hostname string, now time.Time, existing *OwnershipMarker) error {
	if err := ValidateUsername(username); err != nil {
		return err
	}
	createdAt := now.UTC()
	if existing != nil && !existing.CreatedAt.IsZero() {
		createdAt = existing.CreatedAt.UTC()
	}
	marker := OwnershipMarker{
		ManagedBy:  OwnershipManagedBy,
		Username:   username,
		LinuxUser:  LinuxUsername(username),
		Hostname:   hostname,
		AccountDir: filepath.Clean(accountDir),
		CreatedAt:  createdAt,
		UpdatedAt:  now.UTC(),
	}
	if existing != nil {
		marker.QuotaUID = existing.QuotaUID
		marker.QuotaGID = existing.QuotaGID
	}
	encoded, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	markerPath := filepath.Join(accountDir, OwnershipMarkerFile)
	return WriteFileAtomic(markerPath, encoded, 0o644)
}

// SafeRemoveManagedAccountDir deletes a managed account directory only after re-verifying
// path containment and the ownership marker.
func SafeRemoveManagedAccountDir(managedRoot, username string) error {
	accountDir, err := ManagedAccountDir(managedRoot, username)
	if err != nil {
		return err
	}
	_, exists, err := EnsureNoSymlink(accountDir)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if _, err := ReadAndVerifyOwnershipMarker(accountDir, username); err != nil {
		claimPath, e := deletionClaimPath(managedRoot, username)
		if e != nil {
			return e
		}
		if _, e = readOwnershipRecord(claimPath, accountDir, username); e != nil {
			return err
		}
	}
	if err := os.RemoveAll(accountDir); err != nil {
		return err
	}
	return syncDirectory(managedRoot)
}

func deletionClaimPath(managedRoot, username string) (string, error) {
	if e := ValidateUsername(username); e != nil {
		return "", e
	}
	return safeChildPath(managedRoot, ".hosting-native-delete-"+username+".json")
}
