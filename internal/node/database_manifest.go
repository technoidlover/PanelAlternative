package node

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type FileDatabaseManifestStore struct{ Root string }

func (s *FileDatabaseManifestStore) path(username string, create bool) (string, bool, error) {
	if err := ValidateUsername(username); err != nil {
		return "", false, err
	}
	if !filepath.IsAbs(s.Root) {
		return "", false, fmt.Errorf("%w: absolute database state root required", ErrInvalidInput)
	}
	// Check every ancestor as well as the final directory: Lstat on the leaf
	// alone would follow a symlink in /srv/hosting-native.
	for p := filepath.Clean(s.Root); ; p = filepath.Dir(p) {
		if _, _, err := EnsureNoSymlink(p); err != nil {
			return "", false, err
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	_, exists, err := EnsureNoSymlink(s.Root)
	if err != nil {
		return "", false, err
	}
	if !exists && !create {
		return "", false, nil
	}
	if !exists {
		if err = os.MkdirAll(s.Root, 0o700); err != nil {
			return "", false, err
		}
		if err = secureDatabaseStatePath(s.Root, true, true); err != nil {
			return "", false, err
		}
		if err = syncDirectory(filepath.Dir(s.Root)); err != nil {
			return "", false, err
		}
	}
	if err = secureDatabaseStatePath(s.Root, true, false); err != nil {
		return "", false, err
	}
	p := filepath.Join(s.Root, username+".json")
	_, exists, err = EnsureNoSymlink(p)
	if err != nil {
		return "", false, err
	}
	if exists {
		if err = secureDatabaseStatePath(p, false, false); err != nil {
			return "", false, err
		}
	}
	return p, exists, nil
}

func (s *FileDatabaseManifestStore) Load(username string) (*DatabaseManifest, error) {
	p, exists, err := s.path(username, false)
	if err != nil || !exists {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return nil, err
	}
	if len(data) > 65536 {
		return nil, fmt.Errorf("%w: oversized database manifest", ErrOwnershipViolation)
	}
	var manifest DatabaseManifest
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err = d.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("%w: invalid database manifest", ErrOwnershipViolation)
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("%w: trailing database manifest data", ErrOwnershipViolation)
	}
	if err = validateDatabaseManifest(&manifest, username); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func (s *FileDatabaseManifestStore) Save(manifest *DatabaseManifest) error {
	if err := validateDatabaseManifest(manifest, manifest.Username); err != nil {
		return err
	}
	p, _, err := s.path(manifest.Username, true)
	if err != nil {
		return err
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if len(data) > 65536 {
		return fmt.Errorf("%w: oversized database manifest", ErrInvalidInput)
	}
	if err = WriteFileAtomic(p, data, 0o600); err != nil {
		return err
	}
	return secureDatabaseStatePath(p, false, false)
}

func (s *FileDatabaseManifestStore) Remove(username string) error {
	p, exists, err := s.path(username, false)
	if err != nil || !exists {
		return err
	}
	if err = os.Remove(p); err != nil {
		return err
	}
	return syncDirectory(s.Root)
}
