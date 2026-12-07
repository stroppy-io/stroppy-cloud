package activities

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/graphene-ci/pipeline/pkg/machine"
)

// Wire names of the host file activities.
const (
	NameFileRead  = "stroppy.file.read"
	NameFileWrite = "stroppy.file.write"
)

// fileReadMax caps one read (ctx.file.read returns the whole text).
const fileReadMax = 8 << 20

// The modes of a written file and its directories.
const (
	fileMode      os.FileMode = 0o644
	directoryMode os.FileMode = 0o755
)

// HostFS is the machine's file system as the agent sees it: paths under
// the machine's root (the agent's chroot). The interpreter builds it with
// machine.Root(); a test with a directory of its own.
type HostFS struct {
	Root string
}

// path is a machine path on the host this body runs on: under the given
// root, else under the one the agent set (its chroot).
func (fs HostFS) path(machinePath string) string {
	if fs.Root == "" {
		return machine.Path(machinePath)
	}

	return filepath.Join(fs.Root, machinePath)
}

// FileReadRequest is one file of the machine to read.
type FileReadRequest struct {
	Path string `json:"path"`
	// MaxBytes caps the content (0 = fileReadMax); past it the text is
	// cut and Truncated set.
	MaxBytes int `json:"max_bytes,omitempty"`
	// MissingOK reports a missing file as data instead of an activity error.
	MissingOK bool `json:"missing_ok,omitempty"`
}

// FileReadResult is the file's text or an expected absence.
type FileReadResult struct {
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
	Missing   bool   `json:"missing,omitempty"`
}

// ReadFile reads a file of the machine: ctx.file.read's body.
func (fs HostFS) ReadFile(_ context.Context, req FileReadRequest) (FileReadResult, error) {
	limit := req.MaxBytes
	if limit <= 0 || limit > fileReadMax {
		limit = fileReadMax
	}

	full := fs.path(req.Path)

	file, err := os.Open(full)
	if req.MissingOK && errors.Is(err, os.ErrNotExist) {
		return FileReadResult{Missing: true}, nil
	}

	if err != nil {
		return FileReadResult{}, fmt.Errorf("read %s: %w", req.Path, err)
	}

	defer file.Close()

	content, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return FileReadResult{}, fmt.Errorf("read %s: %w", req.Path, err)
	}

	return FileReadResult{Content: string(content[:min(len(content), limit)]), Truncated: len(content) > limit}, nil
}

// HostWriteRequest is files to write on the machine: path -> content.
type HostWriteRequest struct {
	Files map[string]string `json:"files"`
}

// HostWriteResult lists the paths written, in order.
type HostWriteResult struct {
	Paths []string `json:"paths"`
}

// WriteFiles writes files on the machine, making their directories:
// ctx.files.write's body. The order is the paths' own, so the answer is
// deterministic whatever the map's iteration.
func (fs HostFS) WriteFiles(_ context.Context, req HostWriteRequest) (HostWriteResult, error) {
	paths := slices.Sorted(maps.Keys(req.Files))
	written := make([]string, 0, len(paths))

	for _, path := range paths {
		full := fs.path(path)
		if err := os.MkdirAll(filepath.Dir(full), directoryMode); err != nil {
			return HostWriteResult{}, fmt.Errorf("write %s: %w", path, err)
		}

		if err := os.WriteFile(full, []byte(req.Files[path]), fileMode); err != nil {
			return HostWriteResult{}, fmt.Errorf("write %s: %w", path, err)
		}

		written = append(written, path)
	}

	return HostWriteResult{Paths: written}, nil
}
