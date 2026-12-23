// Package presets stores inputs and binding for a test, without pinning a major line to a release.
package presets

import (
	"context"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Registry reads a visible package and its immutable releases.
type Registry interface {
	Get(ctx context.Context, tenantID *uuid.UUID, owner, name string) (packages.Package, error)
	ReleaseOf(ctx context.Context, tenantID *uuid.UUID, owner, name, ver string) (packages.Release, error)
}

// Resolver resolves and checks the stored inputs against the newly selected release each time.
type Resolver struct{ registry Registry }

// NewResolver builds a resolver over the tenant-visible registry.
func NewResolver(registry Registry) Resolver { return Resolver{registry: registry} }

// Resolved identifies the exact test and closure checked by Resolve.
type Resolved struct {
	// Test is the test's exact address, owner/name@X.Y.Z.
	Test          string            `json:"test"`
	ClosureSHA256 string            `json:"closure_sha256"`
	Manifest      *abi.TestManifest `json:"manifest"`
}

func (r Resolver) release(
	ctx context.Context, tenantID uuid.UUID, line version.Module, exact string,
) (packages.Release, error) {
	if exact == "" {
		pkg, err := r.registry.Get(ctx, &tenantID, line.Owner, line.Name)
		if err != nil {
			return packages.Release{}, err
		}

		exact = latestStable(pkg.Versions, line.Major)
		if exact == "" {
			return packages.Release{}, errs.NotFound("stable release of " + line.String()).Because(
				"preset_release_not_found")
		}
	}

	return r.registry.ReleaseOf(ctx, &tenantID, line.Owner, line.Name, exact)
}

func latestStable(versions []packages.VersionSummary, major int) string {
	var best version.Version

	found := false

	for _, summary := range versions {
		ver, err := version.Parse(summary.Version)
		if err == nil && ver.Major == major && ver.IsRelease() && !summary.Yanked && (!found || best.Less(ver)) {
			best, found = ver, true
		}
	}

	if !found {
		return ""
	}

	return best.String()
}

// Resolve checks a single release. A broken latest release never falls back to an earlier one.
func (r Resolver) Resolve(ctx context.Context, tenantID uuid.UUID, address string,
	inputs map[string]any,
) (Resolved, error) {
	line, exact, err := packages.ParseTest(address)
	if err != nil {
		return Resolved{}, err
	}

	release, err := r.release(ctx, tenantID, line, exact)
	if err != nil {
		return Resolved{}, err
	}

	if release.Yanked() {
		return Resolved{}, errs.Conflict(release.Address() + " is yanked").Because("release_yanked")
	}

	if release.Test == nil {
		return Resolved{}, errs.NotFound(address + " is not a test").Because("test_not_found")
	}

	if err := validateInputs(release.Test, inputs); err != nil {
		return Resolved{}, err
	}

	return Resolved{Test: release.Address(), ClosureSHA256: release.ClosureSHA256, Manifest: release.Test}, nil
}

func validateInputs(test *abi.TestManifest, inputs map[string]any) error {
	for key := range inputs {
		if !hasInput(test.Inputs, key) {
			return errs.Invalid("unknown input "+key).Because("preset_inputs_invalid", "input", key)
		}
	}

	var schema schemapb.Schema
	if err := protojson.Unmarshal(test.Schema, &schema); err != nil {
		return errs.Wrap(errs.CodeInternal, "published test form", err)
	}

	// The check bakes a copy: a bake resolves the values it is given in
	// place, and the inputs stay what the tenant gave.
	_, validation, err := schema.Bake(copiedInputs(inputs))
	if err != nil {
		return errs.Wrap(errs.CodeInternal, "validate published test form", err)
	}

	if validation.Blocking() {
		problem := errs.New(errs.CodeValidation, "preset inputs do not match the test form").Because("preset_inputs_invalid")
		problem.Validation = validation

		return problem
	}

	return nil
}

// copiedInputs is a deep copy of a launch's inputs: a bake resolves the
// values it is given in place, down to a list's items and an object's
// fields, and what the tenant gave stays as it is.
func copiedInputs(inputs map[string]any) map[string]any {
	out := make(map[string]any, len(inputs))
	for key, value := range inputs {
		out[key] = copiedValue(value)
	}

	return out
}

// copiedValue copies the JSON values an input holds.
func copiedValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return copiedInputs(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = copiedValue(item)
		}

		return out
	default:
		return value
	}
}

func hasInput(inputs []abi.InputM, key string) bool {
	for _, input := range inputs {
		if input.Key == key {
			return true
		}
	}

	return false
}
