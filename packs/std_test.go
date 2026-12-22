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
// and stands on a link, the test names what is under test, and the files
// each machine gets are written with the addresses of a bound stand.
func TestStandsOfStdAreObservedAndLinked(t *testing.T) {
	t.Parallel()

	dirs, err := filepath.Glob("stroppy/*@v*")
	require.NoError(t, err)

	// The launches of a test whose input changes what stands: its default
	// first.
	variants := map[string][]map[string]any{
		"stroppy/tpcds-trino-s3@v0": {
			nil, {"storage": "ceph"}, {"storage": "garage"}, {"storage": "s3r"}, {"storage": "seaweedfs"},
		},
		"stroppy/tpcc-cockroach@v0": {nil, {"nodes": "1"}},
		"stroppy/tpcc-picodata@v0":  {nil, {"copies": 2, "version": "26.1"}},
		"stroppy/tpcc-mysql@v0": {
			nil, {"copies": "async", "proxy": true}, {"copies": "semi_sync", "version": "8.0"}, {"copies": "group", "proxy": true},
		},
		"stroppy/tpcc-mariadb@v0": {
			nil, {"copies": "async", "proxy": true}, {"copies": "semi_sync"}, {"copies": "galera", "proxy": true},
		},
		"stroppy/tpch-mpp@v0": {nil, {"release": "greenplum-6.27.1", "hosts": 3}},
		"stroppy/tpcc-ydb@v0": {nil, {"erasure": "block-4-2"}},
	}

	for _, dir := range []string{"tpcc@v0", "tpcb@v0", "simple@v1", "execute-sql@v1"} {
		for _, database := range []string{
			"postgres-17", "postgres-18", "orioledb", "mysql", "mariadb", "cockroach", "picodata", "ydb", "pg-noop",
		} {
			if dir == "tpcc@v0" && database == "pg-noop" {
				continue
			}

			variants["stroppy/"+dir] = append(variants["stroppy/"+dir], map[string]any{"database": database})
		}
	}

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

			launches := variants[filepath.ToSlash(dir)]
			if launches == nil {
				launches = []map[string]any{nil}
			}

			for _, test := range report.Tests {
				for _, inputs := range launches {
					loaded, bound := launched(t, evaluator, resolved.Closure, pkg, test.Key, inputs)

					system, err := decl.SystemOf(loaded.Thread, loaded.Test, loaded.Inputs)
					require.NoError(t, err)
					require.NotEmpty(t, system, "the test names nothing under test")

					requireObserved(t, bound)
					requireWritten(t, loaded.Thread, bound)
					loaded.Stop()
				}
			}
		})
	}

	require.Positive(t, checked)
}

// launched is a test of a package with the given inputs, its stand bound to
// machines that have addresses and answering as on them.
func launched(t *testing.T, evaluator *host.Host, closure host.Closure, pkg version.Module, test string,
	inputs map[string]any,
) (*host.Loaded, *bind.Bound) {
	t.Helper()

	loaded, err := evaluator.Load(t.Context(), closure, pkg, test, inputs)
	require.NoError(t, err)

	binding, err := bindtest.Every(loaded.Thread, loaded.Test, loaded.Inputs, "yandex", spec.Binding{}, bindtest.Reference())
	require.NoError(t, err)

	bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs,
		bind.Profile{Provider: "yandex", Name: "default", Region: "ru-central1"}, nil, binding, 1000)
	require.NoError(t, err)

	for i, machine := range bound.All {
		machine.Value.IP = fmt.Sprintf("10.77.0.%d", i+10)
	}

	return loaded, bound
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
		// It has no metrics: it is alone on its machine, whose agent tells its load.
		require.True(t, observed[service.Key] || service.Key == "pg_noop", "nothing answers the metrics of service %s", service.Key)
		require.True(t, linked[service.Key], "service %s stands on no link", service.Key)
	}
}

// requireWritten evaluates what each machine gets — files, commands,
// environment — with the addresses of the bound stand.
func requireWritten(t *testing.T, thread *starlark.Thread, bound *bind.Bound) {
	t.Helper()

	defer decl.WithResolver(thread, boundAddresses{bound})()

	for _, service := range bound.Stand.Services {
		for _, machine := range decl.Select(bound.Roles[service.On.Role.Key], service.On) {
			value := decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)

			for _, written := range []starlark.Value{service.Files, service.Cmd, service.Env} {
				function, isFunction := written.(starlark.Callable)
				if !isFunction {
					continue
				}

				result, err := starlark.Call(thread, function, starlark.Tuple{value}, nil)
				require.NoError(t, err, "%s on %s", service.Key, machine.Name)

				if os.Getenv("STROPPY_PACK_SHOW_FILES") != "" {
					t.Logf("%s@%s %s", service.Key, machine.Name, result)
				}
			}
		}
	}
}
