package activities

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/graphene-ci/pipeline/pkg/machine"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Wire names of the host file activities.
const (
	NameFileRead  = "stroppy.file.read"
	NameFileWrite = "stroppy.file.write"
)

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
	// MissingOK reports a missing file as data instead of an activity error.
	MissingOK bool `json:"missing_ok,omitempty"`
}

// FileReadResult is the file's text, an expected absence, or a file the
// engine cannot carry as an answer.
type FileReadResult struct {
	Content string `json:"content"`
	Missing bool   `json:"missing,omitempty"`
	// TooLarge names a file past what an activity's answer may be; Size is
	// the file's.
	TooLarge bool  `json:"too_large,omitempty"`
	Size     int64 `json:"size,omitempty"`
}

// ReadFile reads a file of the machine: ctx.file.read's body. A file the
// engine cannot carry is named with its size, not read: sent as it is, the
// answer would be refused as a payload and the activity retried without end.
func (fs HostFS) ReadFile(_ context.Context, req FileReadRequest) (FileReadResult, error) {
	full := fs.path(req.Path)

	info, err := os.Stat(full)
	if req.MissingOK && errors.Is(err, os.ErrNotExist) {
		return FileReadResult{Missing: true}, nil
	}

	if err != nil {
		return FileReadResult{}, fmt.Errorf("read %s: %w", req.Path, err)
	}

	if info.Size() > spec.MaxPayloadBytes {
		return FileReadResult{TooLarge: true, Size: info.Size()}, nil
	}

	content, err := os.ReadFile(full)
	if err != nil {
		return FileReadResult{}, fmt.Errorf("read %s: %w", req.Path, err)
	}

	result := FileReadResult{Content: string(content)}
	if !PayloadFits(result) {
		return FileReadResult{TooLarge: true, Size: info.Size()}, nil
	}

	return result, nil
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
