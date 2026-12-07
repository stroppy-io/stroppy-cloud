package lsp

import (
	"path"
	"strings"

	"go.lsp.dev/uri"
)

// Layout is where the client holds a dependency's files: under Root, one
// directory per module address, and below it one per version when the
// client keeps versions side by side (the web editor's
// /packs/<owner>/<name>@v0/<version>) or none (a packs/ tree on disk).
type Layout struct {
	Root      string
	Versioned bool
	// Stubs is the directory of the core modules' stubs (abistub.go): the
	// web editor reads them through StubRequest, a stdio client from the
	// files WriteStubs leaves there.
	Stubs string
}

// dir is the directory of a module's files.
func (l Layout) dir(addr, ver string) string {
	if l.Versioned {
		return path.Join(l.Root, addr, ver)
	}

	return path.Join(l.Root, addr)
}

// path is a document's workspace file: a package file by its path in the
// package, a dependency's as owner/name@vN/<path>; a document outside both
// keeps its own path (the workspace does not know it).
func (s *Session) path(document uri.URI) string {
	full := document.FsPath()
	if file, own := strings.CutPrefix(full, s.Root+"/"); own {
		return file
	}

	if s.Deps.Stubs != "" {
		if file, stub := strings.CutPrefix(full, s.Deps.Stubs+"/"); stub && stubModule(file) != "" {
			return file
		}
	}

	for _, addr := range s.ws.Dependencies() {
		module, found := s.ws.deps.Get(addr)
		if !found {
			continue
		}

		if file, under := strings.CutPrefix(full, s.Deps.dir(addr, module.Version.String())+"/"); under {
			return addr + "/" + file
		}
	}

	return full
}

// docURI is a workspace file's document: a package file under Root, a
// dependency's under its module's directory of the layout.
func (s *Session) docURI(file string) uri.URI {
	if stubModule(file) != "" && s.Deps.Stubs != "" {
		return uri.File(s.Deps.Stubs + "/" + file)
	}

	if addr, err := ParseAddress(file); err == nil {
		if module, found := s.ws.deps.Get(addr.Module.String()); found && addr.Module != s.ws.pkg {
			return uri.File(s.Deps.dir(addr.Module.String(), module.Version.String()) + "/" + addr.File)
		}
	}

	return uri.File(s.Root + "/" + file)
}

// readOnly tells whether a workspace file is not the package's: a
// dependency's file or a stub. The client may open one, its text stays the
// closure's.
func (s *Session) readOnly(file string) bool {
	if stubModule(file) != "" {
		return true
	}

	addr, err := ParseAddress(file)

	return err == nil && addr.Module != s.ws.pkg
}
