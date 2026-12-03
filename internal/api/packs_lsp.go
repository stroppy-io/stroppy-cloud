package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/lsp"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// PackOpener is the registry seen by the LSP door: a package version's
// closure and files, and a live check of files as the editor holds them.
type PackOpener struct {
	handler *Handler
}

// Tenant resolves the tenant for a verified actor: the service refuses a
// caller who is not a member at all (the same rule every /t/{slug} door
// applies through tenantOf). The actor is the one the caller presented,
// never whatever a long-lived session's context may hold.
func (o *PackOpener) Tenant(ctx context.Context, actor auth.Actor, tenantSlug string) (tenant.Tenant, error) {
	return o.handler.deps.Tenants.Get(ctx, actor, tenantSlug)
}

// NewPackOpener builds it over the API handler's services.
func NewPackOpener(handler *Handler) *PackOpener { return &PackOpener{handler: handler} }

// Open resolves the version's closure for the tenant: the version's own
// files as the initial documents, its dependencies read-only.
func (o *PackOpener) Open(
	ctx context.Context, actor auth.Actor, tenantSlug string, pkg version.Module, ver string,
) (lsp.Options, error) {
	if o.handler.deps.Packages == nil {
		return lsp.Options{}, errs.New(errs.CodeUnavailable, "the package registry is off")
	}

	ten, err := o.Tenant(ctx, actor, tenantSlug)
	if err != nil {
		return lsp.Options{}, err
	}

	extra := map[string]string{fmt.Sprintf("%s@v%d", pkg.Path(), pkg.Major): ver}

	pinned, err := o.handler.deps.Packages.Resolve(ctx, &ten.ID, pkg, extra)
	if err != nil {
		return lsp.Options{}, err
	}

	closure, err := o.handler.deps.Packages.ClosureFiles(ctx, pinned)
	if err != nil {
		return lsp.Options{}, err
	}

	files, err := o.handler.deps.Packages.Files(ctx, &ten.ID, pkg.Owner, pkg.Name, ver)
	if err != nil {
		return lsp.Options{}, err
	}

	texts := map[string]string{}
	for name, file := range files {
		texts[name] = string(file.Content)
	}

	return lsp.Options{Pkg: pkg, Closure: closure, Texts: texts, LogsQL: o.handler.deps.LogsQL}, nil
}

// Check runs the §7.3 checks and the package's tests over the session's
// files and returns the verdict as text.
func (o *PackOpener) Check(
	ctx context.Context, actor auth.Actor, tenantSlug string, opts lsp.Options, file string,
) (string, error) {
	ten, err := o.Tenant(ctx, actor, tenantSlug)
	if err != nil {
		return "", err
	}

	files := map[string]host.File{}

	for name, text := range opts.Texts {
		decoded, err := host.NewFile(name, []byte(text))
		if err != nil {
			return "", errs.Invalid(err.Error())
		}

		files[name] = decoded
	}

	out, err := o.handler.deps.Packages.Check(ctx, actor, &ten.ID, files, true)
	if err != nil {
		return "", err
	}

	return verdictOf(out, file), nil
}

// verdictOf formats a check's outcome for the editor: diagnostics, then
// the test cases of the file the lens sits on (all when none).
func verdictOf(out *packages.PublishOutcome, file string) string {
	var verdict strings.Builder

	for _, diag := range out.Diagnostics {
		fmt.Fprintln(&verdict, diag)
	}

	passed := 0

	for _, testCase := range out.Tests {
		if file != "" && testCase.File != file {
			continue
		}

		if testCase.OK {
			passed++

			continue
		}

		fmt.Fprintf(&verdict, "FAIL %s (%s:%d): %s\n", testCase.Name, testCase.File, testCase.Line, testCase.Error)
	}

	fmt.Fprintf(&verdict, "pack test: %d passed, %d failed\n", passed, len(out.Tests)-passed)

	return strings.TrimSpace(verdict.String())
}
