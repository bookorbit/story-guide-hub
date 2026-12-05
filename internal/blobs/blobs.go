// Package blobs keeps guide files on disk, each under the SHA-256 of its bytes. A file never
// changes once written, so a backup only ever has new files to copy.
package blobs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

type Store struct {
	root string
}

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func Open(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// Hash is the name a file is kept under.
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Path is where a file is kept. The hash is checked, so no other path can be made from it.
func (s *Store) Path(hash string) (string, error) {
	if !hashPattern.MatchString(hash) {
		return "", fmt.Errorf("not a file hash: %q", hash)
	}
	return filepath.Join(s.root, hash[:2], hash+".storyguide"), nil
}

// Put writes a file whole or not at all, and returns its hash.
func (s *Store) Put(data []byte) (string, error) {
	hash := Hash(data)
	path, _ := s.Path(hash)
	if _, err := os.Stat(path); err == nil {
		return hash, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".incoming-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o640); err != nil {
		return "", err
	}
	return hash, os.Rename(tmp.Name(), path)
}

func (s *Store) Remove(hash string) error {
	path, err := s.Path(hash)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// FreeBytes is the space left on the disk the files are on, or -1 when it cannot be told.
func (s *Store) FreeBytes() int64 {
	return freeBytes(s.root)
}
