package packages

import (
	"errors"
	"fmt"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// ErrClosureUnavailable is a release that cannot run: its stored digest
// no longer matches the content the blob store serves.
var ErrClosureUnavailable = errors.New("closure unavailable")

// bareClosure is a pinned closure as the document a digest is computed
// from: modules by address, exact versions, files by hash and size, no
// content.
func bareClosure(pinned map[string]PinnedModule) *spec.Closure {
	out := &spec.Closure{Modules: make(map[string]spec.ClosureModule, len(pinned))}

	for addr, mod := range pinned {
		files := make(map[string]spec.ClosureFile, len(mod.Files))
		for name, info := range mod.Files {
			files[name] = spec.ClosureFile{SHA256: info.SHA256, Size: info.Size}
		}

		out.Modules[addr] = spec.ClosureModule{Version: mod.Version, Files: files}
	}

	return out
}

// closureDigest is the identity of a pinned closure: the digest of its
// document without content.
func closureDigest(pinned map[string]PinnedModule) (string, error) {
	digest, err := bareClosure(pinned).Digest()
	if err != nil {
		return "", fmt.Errorf("closure digest: %w", err)
	}

	return digest, nil
}

// documentOf is a closure with content as the registry sends it to a run.
func documentOf(closure host.Closure) *spec.Closure {
	out := &spec.Closure{Modules: make(map[string]spec.ClosureModule, len(closure))}

	for addr, mod := range closure {
		files := make(map[string]spec.ClosureFile, len(mod.Files))
		for name, file := range mod.Files {
			files[name] = spec.ClosureFile{SHA256: file.SHA256, Size: int64(len(file.Content)), Content: file.Content}
		}

		out.Modules[addr] = spec.ClosureModule{Version: mod.Version.String(), Files: files}
	}

	return out
}
