package lsp

import (
	"context"
	"errors"
	"math"
	"strings"

	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Diagnostic is one problem the editor shows in a file: the §7.3 checks'
// own code, severity and text, at a 1-based line and column.
type Diagnostic struct {
	File     string `json:"file"`
	Line     int32  `json:"line"`
	Col      int32  `json:"col"`
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	// Params are the check's details (the key, the kind, the language): what a
	// quick fix acts on and what the client words the message from.
	Params map[string]string `json:"params,omitempty"`
}

// Check runs the publication checks live over the workspace as the client
// holds it — the same host and the same checks a publish runs, nothing
// stored — and returns every diagnostic of every package file. A syntax
// error in a file is reported for that file first; the rest still runs
// so one broken file does not blind the others.
func (ws *Workspace) Check(ctx context.Context) ([]Diagnostic, error) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()

	closure := host.Closure{}
	for addr, module := range ws.deps {
		closure[addr] = module
	}

	files := map[string]host.File{}
	syntaxErrors := []Diagnostic{}

	for name, text := range ws.texts {
		if !isStarlark(name) && !isLocale(name) {
			continue
		}

		file, err := host.NewFile(name, []byte(text))
		if err != nil {
			syntaxErrors = append(syntaxErrors, Diagnostic{
				File: name, Severity: check.SevError, Code: check.CodeEvalFailed, Message: err.Error(),
			})

			continue
		}

		files[name] = file
	}

	for name, idx := range ws.files {
		var syntaxErr syntax.Error

		switch {
		case idx.Err == nil:
		case errors.As(idx.Err, &syntaxErr):
			syntaxErrors = append(syntaxErrors, Diagnostic{
				File: name, Line: syntaxErr.Pos.Line, Col: syntaxErr.Pos.Col,
				Severity: check.SevError, Code: check.CodeEvalFailed, Message: syntaxErr.Msg,
			})
		default:
			syntaxErrors = append(syntaxErrors, Diagnostic{
				File: name, Severity: check.SevError, Code: check.CodeEvalFailed, Message: idx.Err.Error(),
			})
		}
	}

	ver, _ := version.Parse(manifestVersion(ctx, files))
	closure.Put(ws.pkg, ver, files)

	limits := ws.Limits
	if limits == (host.Limits{}) {
		limits = host.DefaultLimits()
	}

	result, err := host.New(provider.Builtin(), limits, ws.LogsQL).Evaluate(ctx, closure, ws.pkg)
	if err != nil {
		return nil, err
	}

	out := syntaxErrors
	for _, d := range result.Diagnostics {
		out = append(out, Diagnostic{
			File: d.File, Line: clamp32(d.Line), Col: clamp32(d.Col), Severity: d.Severity, Code: d.Code, Message: d.Message,
			Params: d.Params,
		})
	}

	return out, nil
}

// isStarlark reports whether a package file is Starlark source.
func isStarlark(name string) bool { return strings.HasSuffix(name, ".star") }

// isLocale reports whether a package file is a locale text.
func isLocale(name string) bool { return strings.HasSuffix(name, ".json") }

// manifestVersion is the package's declared version (X.Y.Z-rc.N) from its
// pack.star, "0.0.0" when it does not parse.
func manifestVersion(ctx context.Context, files map[string]host.File) string {
	manifest, err := host.ReadManifest(ctx, files)
	if err != nil || manifest == nil {
		return "0.0.0"
	}

	return manifest.Version
}

// clamp32 is an int as int32, clamped (a line or column is small).
func clamp32(value int) int32 {
	if value > math.MaxInt32 {
		return math.MaxInt32
	}

	if value < math.MinInt32 {
		return math.MinInt32
	}

	return int32(value)
}
