package packrun

import (
	"context"
	"fmt"
	"time"

	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// snapshotTimeout bounds one machine snapshot.
const snapshotTimeout = 2 * time.Minute

// starlarkSteps is the Starlark step budget of a run's evaluation: the
// host's limits, read from the run's.
func starlarkSteps(maxSteps uint64) uint64 { return maxSteps }

// loadedPack is the package of a run: its closure as the registry sent it
// and as the host reads it, the module and the loaded test.
type loadedPack struct {
	closure *spec.Closure
	files   host.Closure
	module  version.Module
	test    *host.Loaded
}

// load fetches the closure from the registry and loads the test on a host
// whose @ctx bodies are this run's (they read the run as it fills in).
func (r *run) load(ctx pipeline.Context) (*loadedPack, error) {
	address, err := r.in.Address()
	if err != nil {
		return nil, platform(spec.FailRefused, err, "", nil)
	}

	actx := workflow.WithActivityOptions(ctx.Context, runQueue(ctx, fetchTimeout))

	var fetched activities.FetchClosureResult

	err = workflow.ExecuteActivity(actx, activities.NameClosureFetch, activities.FetchClosureRequest{
		Registry: r.in.Registry, Tenant: r.in.Tenant, SHA256: r.in.Closure.SHA256,
	}).Get(ctx, &fetched)
	if err != nil {
		return nil, platform(spec.FailClosure, err, "", map[string]string{"sha256": r.in.Closure.SHA256})
	}

	module, err := version.ParseModule(address.Module)
	if err != nil {
		return nil, platform(spec.FailRefused, err, "", nil)
	}

	files, err := hostClosure(fetched.Closure)
	if err != nil {
		return nil, platform(spec.FailClosure, err, "", nil)
	}

	h := host.New(provider.Builtin(), host.Limits{MaxSteps: starlarkSteps(r.in.Limits.MaxSteps)}, nil)
	h.Ctx = r.impls()

	// The workflow has no Go context to cancel the thread with; the run's
	// end stops the goroutine the thread runs in.
	test, err := h.Load(context.Background(), files, module, address.Key, r.in.Inputs)
	if err != nil {
		return nil, packageFailure(err)
	}

	return &loadedPack{closure: fetched.Closure, files: files, module: module, test: test}, nil
}

// hostClosure is the closure as the host reads it: modules by address,
// files by name with their content (hashes checked again by NewFile).
func hostClosure(closure *spec.Closure) (host.Closure, error) {
	out := host.Closure{}

	for _, address := range closure.Addresses() {
		module, err := version.ParseModule(address)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", address, err)
		}

		pinned := closure.Modules[address]

		ver, err := version.Parse(pinned.Version)
		if err != nil {
			return nil, fmt.Errorf("%s@%s: %w", address, pinned.Version, err)
		}

		files := make(map[string]host.File, len(pinned.Files))
		for name, file := range pinned.Files {
			built, err := host.NewFile(name, file.Content)
			if err != nil {
				return nil, fmt.Errorf("%s/%s: %w", address, name, err)
			}

			files[name] = built
		}

		out.Put(module, ver, files)
	}

	return out, nil
}

// release is the loaded thread's stop.
func (l *loadedPack) release() { l.test.Stop() }
