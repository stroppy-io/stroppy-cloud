// Package presets stores inputs and binding for a pack test, without pinning a major line to a release.
package presets

import (
	"context"
	"fmt"
	"regexp"
	"strings"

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
	Test          string            `json:"test"`
	ClosureSHA256 string            `json:"closure_sha256"`
	Manifest      *abi.TestManifest `json:"manifest"`
}

type selector struct {
	module version.Module
	exact  string
	key    string
}

var keyPattern = regexp.MustCompile(abi.KeyPattern)

func parseSelector(address string) (selector, error) {
	path, tail, found := strings.Cut(address, "@")
	ver, key, separator := strings.Cut(tail, "/")

	if !found || !separator || !keyPattern.MatchString(key) {
		return selector{}, invalidAddress()
	}

	if strings.HasPrefix(ver, "v") {
		mod, err := version.ParseModule(path + "@" + ver)
		if err != nil || mod.String() != path+"@"+ver {
			return selector{}, invalidAddress()
		}

		return selector{module: mod, key: key}, nil
	}

	parsed, err := version.Parse(ver)
	if err != nil || parsed.String() != ver {
		return selector{}, invalidAddress()
	}

	mod, err := version.ParseModule(fmt.Sprintf("%s@v%d", path, parsed.Major))
	if err != nil {
		return selector{}, invalidAddress()
	}

	return selector{module: mod, exact: ver, key: key}, nil
}

func invalidAddress() error {
	return errs.Invalid("want owner/name@vN/key or owner/name@X.Y.Z[-rc.N]/key").Because("test_address")
}

func (r Resolver) release(ctx context.Context, tenantID uuid.UUID, sel selector) (packages.Release, error) {
	ver := sel.exact
	if ver == "" {
		pkg, err := r.registry.Get(ctx, &tenantID, sel.module.Owner, sel.module.Name)
		if err != nil {
			return packages.Release{}, err
		}

		ver = latestStable(pkg.Versions, sel.module.Major)
		if ver == "" {
			return packages.Release{}, errs.NotFound("stable release of " + sel.module.String()).Because(
				"preset_release_not_found")
		}
	}

	return r.registry.ReleaseOf(ctx, &tenantID, sel.module.Owner, sel.module.Name, ver)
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
	sel, err := parseSelector(address)
	if err != nil {
		return Resolved{}, err
	}

	release, err := r.release(ctx, tenantID, sel)
	if err != nil {
		return Resolved{}, err
	}

	if release.Yanked() {
		return Resolved{}, errs.Conflict(release.Address() + " is yanked").Because("release_yanked")
	}

	for _, test := range release.Tests {
		if test.Key != sel.key {
			continue
		}

		if err := validateInputs(test, inputs); err != nil {
			return Resolved{}, err
		}

		return Resolved{
			Test:          sel.module.String() + "/" + release.Version + "/" + sel.key,
			ClosureSHA256: release.ClosureSHA256, Manifest: test,
		}, nil
	}

	return Resolved{}, errs.NotFound(address).Because("test_not_found")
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
