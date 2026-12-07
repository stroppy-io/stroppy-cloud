package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// envCall reads a role's machine from the launch profile as a package does.
func envCall(tb testing.TB, env starlark.Value, method string, kwargs ...starlark.Tuple) (starlark.Value, error) {
	tb.Helper()

	object, ok := builtins.AsObject(env, abi.TEnv)
	require.True(tb, ok)
	fn, err := object.Attr(method)
	require.NoError(tb, err)

	return starlark.Call(&starlark.Thread{Name: "env"}, fn, nil, kwargs)
}

func kw(name, value string) []starlark.Tuple {
	return []starlark.Tuple{{starlark.String(name), starlark.String(value)}}
}

// env.cpu and env.ram_gb read the same lineup that places the machines: the
// vCPU of the class and its RAM in the memory profile, standard by default.
func TestEnvReadsTheLineup(t *testing.T) {
	t.Parallel()

	env, err := EnvWithLineup("yandex", "profile", "ru-central1", "", nil, spec.Lineup{
		Classes:  []spec.Class{{Key: "s", VCPU: 4, Index: 400}, {Key: "m", VCPU: 8, Index: 800}},
		Memories: []spec.Memory{{Key: "standard", GBPerCPU: 4}, {Key: "highmem", GBPerCPU: 8}},
	})
	require.NoError(t, err)

	for _, tc := range []struct{ size, mem, cpu, ram string }{
		{"s", "", "4", "16.0"},
		{"s", "highmem", "4", "32.0"},
		{"m", "standard", "8", "32.0"},
	} {
		t.Run(tc.size+"/"+tc.mem, func(t *testing.T) {
			t.Parallel()

			profile := kw("mem", tc.mem)
			if tc.mem == "" {
				profile = nil
			}

			cpu, err := envCall(t, env, "cpu", append(kw("size", tc.size), profile...)...)
			require.NoError(t, err)
			require.Equal(t, tc.cpu, cpu.String())

			ram, err := envCall(t, env, "ram_gb", append(kw("size", tc.size), profile...)...)
			require.NoError(t, err)
			require.Equal(t, tc.ram, ram.String())
		})
	}
}

// A class or a memory profile outside the lineup is refused by name.
func TestEnvRefusesWhatTheLineupLacks(t *testing.T) {
	t.Parallel()

	env, err := Env("yandex", "profile", "ru-central1", "", nil)
	require.NoError(t, err)

	for _, tc := range []struct{ method, size, mem, want string }{
		{"cpu", "nope", "", `env.cpu: lineup: classes and memories are required: class "nope"`},
		{"cpu", "s", "nope", `env.cpu: lineup: classes and memories are required: memory profile "nope"`},
		{"ram_gb", "nope", "", `env.ram_gb: lineup: classes and memories are required: class "nope"`},
		{"ram_gb", "s", "nope", `env.ram_gb: lineup: classes and memories are required: memory profile "nope"`},
	} {
		t.Run(tc.method+"/"+tc.size+"/"+tc.mem, func(t *testing.T) {
			t.Parallel()

			_, err := envCall(t, env, tc.method, append(kw("size", tc.size), kw("mem", tc.mem)...)...)
			require.ErrorContains(t, err, tc.want)
		})
	}
}
