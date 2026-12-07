package activities

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/graphene-ci/pipeline/pkg/machine"
)

// WriteFiles writes the files under Dir on the machine. A relative Dir is
// resolved against the run workspace, which is the same absolute path on
// the machine, in the agent container and for the machine's docker daemon —
// so the paths returned are valid bind-mount sources. Idempotent: rewrites
// in place.
func WriteFiles(_ context.Context, req WriteFilesRequest) (WriteFilesResult, error) {
	dir, err := workspaceDir(req.Dir)
	if err != nil {
		return WriteFilesResult{}, fmt.Errorf("write files: %w", err)
	}

	base, relDir := dir, "."
	if !filepath.IsAbs(req.Dir) {
		base, relDir = machine.Workspace(), req.Dir
	} else if req.OutputDir != "" {
		return WriteFilesResult{}, fmt.Errorf("output directory requires a relative workspace: %w", os.ErrInvalid)
	} else if err := os.MkdirAll(base, directoryMode); err != nil {
		return WriteFilesResult{}, fmt.Errorf("create file directory: %w", err)
	}

	root, err := os.OpenRoot(base)
	if err != nil {
		return WriteFilesResult{}, fmt.Errorf("open file workspace: %w", err)
	}
	defer root.Close()

	var out WriteFilesResult

	for _, entry := range req.Files {
		rel := strings.TrimLeft(entry.Path, "/")
		if !workspaceChild(rel) {
			return WriteFilesResult{}, fmt.Errorf("bad file path %q: %w", entry.Path, os.ErrInvalid)
		}

		if err := writeWorkspaceFile(root, filepath.Join(relDir, rel), entry); err != nil {
			return WriteFilesResult{}, err
		}

		out.Paths = append(out.Paths, filepath.Join(dir, rel))
	}

	if req.OutputDir != "" {
		if !workspaceChild(req.OutputDir) {
			return WriteFilesResult{}, fmt.Errorf("bad output directory %q: %w", req.OutputDir, os.ErrInvalid)
		}

		if err := root.MkdirAll(filepath.Join(relDir, req.OutputDir), directoryMode); err != nil {
			return WriteFilesResult{}, fmt.Errorf("create output directory: %w", err)
		}

		out.Output = filepath.Join(dir, req.OutputDir)
	}

	return out, nil
}

func workspaceChild(path string) bool {
	return filepath.IsLocal(path) && filepath.Clean(path) != "." && !strings.Contains(path, "..")
}

func writeWorkspaceFile(root *os.Root, name string, entry WorkspaceFile) error {
	mode := fileMode

	if entry.Mode != "" {
		m, err := strconv.ParseUint(entry.Mode, 8, 32)
		if err != nil {
			return fmt.Errorf("write files: mode %q: %w", entry.Mode, err)
		}

		mode = os.FileMode(m)
	}

	if err := root.MkdirAll(filepath.Dir(name), directoryMode); err != nil {
		return fmt.Errorf("create file directory: %w", err)
	}

	if err := root.WriteFile(name, []byte(entry.Content), mode); err != nil {
		return fmt.Errorf("write workspace file: %w", err)
	}

	if err := root.Chmod(name, mode); err != nil {
		return fmt.Errorf("set workspace file mode: %w", err)
	}

	return nil
}

// workspaceDir resolves a directory of the run workspace: absolute paths
// pass through, relative ones are joined to the agent's workspace root.
func workspaceDir(dir string) (string, error) {
	if dir == "" || strings.Contains(dir, "..") {
		return "", fmt.Errorf("invalid directory %q: %w", dir, os.ErrInvalid)
	}

	if filepath.IsAbs(dir) {
		return dir, nil
	}

	ws := machine.Workspace()
	if !filepath.IsAbs(ws) {
		return "", fmt.Errorf("relative dir %q requires an absolute %s: %w", dir, machine.EnvWorkspace, os.ErrInvalid)
	}

	return filepath.Join(ws, dir), nil
}
