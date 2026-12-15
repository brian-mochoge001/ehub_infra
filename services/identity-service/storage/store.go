package storage

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Store keeps private verification evidence outside the database. The database
// stores only the opaque key. A local directory implementation is used in
// development; a production deployment should swap this for encrypted object
// storage with the same contract.
type Store interface {
	Save(content []byte) (string, error)
	Read(key string) ([]byte, error)
	Delete(key string) error
	// ListOlderThan is used by the evidence sweeper after unlinked uploads are
	// expired or account deletion cascades database rows, since the database
	// cannot remove external files itself.
	ListOlderThan(cutoff time.Time) ([]string, error)
}

type LocalStore struct {
	Dir string
}

func NewLocal(dir string) (*LocalStore, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("evidence directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &LocalStore{Dir: dir}, nil
}

func (s *LocalStore) Save(content []byte) (string, error) {
	if len(content) == 0 {
		return "", errors.New("evidence content is empty")
	}
	key, err := randomKey()
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.Dir, key)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return "", err
	}
	return key, nil
}

func (s *LocalStore) Read(key string) ([]byte, error) {
	path, err := s.path(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func (s *LocalStore) Delete(key string) error {
	path, err := s.path(key)
	if err != nil {
		return err
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *LocalStore) ListOlderThan(cutoff time.Time) ([]string, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			keys = append(keys, entry.Name())
		}
	}
	return keys, nil
}

// Open is useful when an HTTP handler wants to stream without buffering the
// whole file. The current gateway transport buffers images under the size cap,
// so the service primarily uses Read.
func (s *LocalStore) Open(key string) (io.ReadCloser, error) {
	path, err := s.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

func (s *LocalStore) path(key string) (string, error) {
	if key == "" || strings.ContainsAny(key, `/\`) || key == "." || key == ".." {
		return "", errors.New("invalid evidence key")
	}
	return filepath.Join(s.Dir, key), nil
}

func randomKey() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
