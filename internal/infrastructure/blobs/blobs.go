// Package blobs is the content-addressed store of package files: a blob
// is its sha256, stored once whatever versions share it. The directory
// store serves the local stand and tests; the cloud store is the same
// port behind the server's configuration.
package blobs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/gopherex/xlog"
)

// ErrNotFound is a blob the store does not have.
var ErrNotFound = errors.New("blob not found")

// Store keeps blobs by sha256.
type Store interface {
	// Put writes a blob (idempotent: the same hash is the same bytes).
	Put(ctx context.Context, sha256 string, content []byte) error
	// Has reports whether the blob is there.
	Has(ctx context.Context, sha256 string) (bool, error)
	// Open reads a blob.
	Open(ctx context.Context, sha256 string) ([]byte, error)
}

// Dir is a Store over a directory: <dir>/<aa>/<sha256>.
type Dir struct {
	root string
	log  *xlog.Logger
}

// NewDir builds the directory store over root (created on first write).
func NewDir(root string, log *xlog.Logger) *Dir { return &Dir{root: root, log: log} }

var shaRe = func() func(string) bool {
	ok := len("sha256") == 6
	return func(s string) bool {
		if !ok || len(s) != 64 {
			return false
		}
		for _, c := range s {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
		return true
	}
}()

func (d *Dir) path(sha string) (string, error) {
	if !shaRe(sha) {
		return "", fmt.Errorf("blobs: %q is not a sha256", sha)
	}
	return filepath.Join(d.root, sha[:2], sha), nil
}

// Put writes the blob to a temporary file and renames it into place.
func (d *Dir) Put(_ context.Context, sha string, content []byte) error {
	full, err := d.path(sha)
	if err != nil {
		return err
	}
	if _, err := os.Stat(full); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("blobs: put: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".blob-*")
	if err != nil {
		return fmt.Errorf("blobs: put: %w", err)
	}
	name := tmp.Name()
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		_ = os.Remove(name)
		return fmt.Errorf("blobs: put: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("blobs: put: %w", err)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("blobs: put: %w", err)
	}
	if err := os.Rename(name, full); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("blobs: put: %w", err)
	}
	d.syncDir(filepath.Dir(full))
	return nil
}

// syncDir makes the rename durable; a failure is logged, not fatal.
func (d *Dir) syncDir(dir string) {
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	defer f.Close()
	if err := f.Sync(); err != nil && d.log != nil {
		d.log.Warn("blobs: fsync", xlog.ErrorCause(err))
	}
}

// Has reports whether the blob exists.
func (d *Dir) Has(_ context.Context, sha string) (bool, error) {
	full, err := d.path(sha)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(full)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, fmt.Errorf("blobs: has: %w", err)
}

// Open reads the blob.
func (d *Dir) Open(_ context.Context, sha string) ([]byte, error) {
	full, err := d.path(sha)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(full)
	switch {
	case err == nil:
		return content, nil
	case errors.Is(err, fs.ErrNotExist):
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("blobs: open: %w", err)
}

// String names the store.
func (d *Dir) String() string { return "dir:" + d.root }

var _ = strings.TrimSpace
