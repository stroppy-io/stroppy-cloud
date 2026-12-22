package packs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind/bindtest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// boundAddresses resolves a stand's references to the machines of a bound
// stand, as the deploy does.
type boundAddresses struct{ bound *bind.Bound }

func (a boundAddresses) Instances(_ string, sel *abi.Selector) ([]decl.Instance, error) {
	machines := decl.Select(a.bound.Roles[sel.Role.Key], sel)

	out := make([]decl.Instance, 0, len(machines))
	for _, machine := range machines {
		out = append(out, decl.Instance{IP: machine.Value.IP, Machine: machine.Value, Role: machine.Role})
	}

	return out, nil
}

func (a boundAddresses) InstanceIP(service string, sel *abi.Selector) (string, error) {
	instances, err := a.Instances(service, sel)
	if err != nil || len(instances) == 0 {
		return "", err
	}

	return instances[0].IP, nil
}

// Every test built on std@v1 is observed and drawn whole: each service of
// its stand answers metrics to the agent, itself or through its exporter,
// and stands on a link, and the files
// each machine gets are written with the addresses of a bound stand.
func TestStandsOfStdAreObservedAndLinked(t *testing.T) {
	t.Parallel()

	dirs, err := filepath.Glob("stroppy/*@v*")
	require.NoError(t, err)

	checked := 0

	for _, dir := range dirs {
		manifest, err := os.ReadFile(filepath.Join(dir, "pack.star"))
		require.NoError(t, err)

		if !strings.Contains(string(manifest), `"stroppy/std@v1"`) {
			continue
		}

		checked++

		t.Run(dir, func(t *testing.T) {
			t.Parallel()

			pkg, err := version.ParseModule(filepath.ToSlash(dir))
			require.NoError(t, err)
			files, err := resolve.ReadDir(dir)
			require.NoError(t, err)
			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
			require.NoError(t, err)

			evaluator := host.New(provider.Builtin(), host.DefaultLimits(), nil)
			report, err := evaluator.Evaluate(t.Context(), resolved.Closure, pkg)
			require.NoError(t, err)
			require.NotEmpty(t, report.Tests)

			for _, test := range report.Tests {
				loaded, err := evaluator.Load(t.Context(), resolved.Closure, pkg, test.Key, nil)
				require.NoError(t, err)

				binding, err := bindtest.Every(loaded.Thread, loaded.Test, loaded.Inputs, "yandex", spec.Binding{}, bindtest.Reference())
				require.NoError(t, err)

				bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs,
					bind.Profile{Provider: "yandex", Name: "default", Region: "ru-central1"}, nil, binding, len(report.Tests)+1000)
				require.NoError(t, err)

				requireObserved(t, bound)
				requireFiles(t, loaded.Thread, bound)
				loaded.Stop()
			}
		})
	}

	require.Positive(t, checked)
}

func requireObserved(t *testing.T, bound *bind.Bound) {
	t.Helper()

	linked, observed := map[string]bool{}, map[string]bool{}
	for _, service := range bound.Stand.Services {
		observed[service.Key] = service.Scrape != ""
	}

	for _, link := range bound.Stand.Links {
		linked[link.From.Key], linked[link.To.Key] = true, true
		// An exporter speaks for a server that has no metrics of its own.
		if link.Label == "metrics" && observed[link.From.Key] {
			observed[link.To.Key] = true
		}
	}

	for _, service := range bound.Stand.Services {
		require.True(t, observed[service.Key], "nothing answers the metrics of service %s", service.Key)
		require.True(t, linked[service.Key], "service %s stands on no link", service.Key)
	}
}

func requireFiles(t *testing.T, thread *starlark.Thread, bound *bind.Bound) {
	t.Helper()

	for i, machine := range bound.All {
		machine.Value.IP = fmt.Sprintf("10.0.0.%d", i+1)
	}

	defer decl.WithResolver(thread, boundAddresses{bound})()

	for _, service := range bound.Stand.Services {
		written, isFunction := service.Files.(starlark.Callable)
		if !isFunction {
			continue
		}

		for _, machine := range decl.Select(bound.Roles[service.On.Role.Key], service.On) {
			value := decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)

			files, err := starlark.Call(thread, written, starlark.Tuple{value}, nil)
			require.NoError(t, err, "%s on %s", service.Key, machine.Name)

			if os.Getenv("STROPPY_PACK_SHOW_FILES") != "" {
				for _, item := range files.(*starlark.Dict).Items() {
					t.Logf("FILE %s@%s %s\n%s", service.Key, machine.Name, item[0], string(item[1].(starlark.String)))
				}
			}
		}
	}
}
