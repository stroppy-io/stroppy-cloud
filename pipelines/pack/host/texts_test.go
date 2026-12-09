package host_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// An input the package declares itself names the package itself: its
// words are the package's own.
func TestOwnerOfAnOwnInput(t *testing.T) {
	t.Parallel()

	c := host.Closure{}
	mod := put(t, c, "acme/y@v0", "0.1.0", map[string]string{
		"pack.star": `pack(name = "acme/y", version = "0.1.0", abi = 1, exports = ["y.star"], locales = "locales")`,
		"y.star": `load("@test", "test", "step", "input")
s_run = step("run")
warehouses = input.int("warehouses", default = 1)
def stand(i, env):
    return []
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
y = test("y", inputs = [warehouses], steps = [s_run], stand = stand, run = run)
`,
		"locales/en.json": `{"tests.y": "Y", "steps.run": "Run", "inputs.warehouses": "Warehouses"}`,
		"locales/ru.json": `{"tests.y": "Y", "steps.run": "Запуск", "inputs.warehouses": "Склады"}`,
	})

	res, err := host.New(nil, host.Limits{}, nil).Evaluate(context.Background(), c, mod)
	require.NoError(t, err)

	own := res.Tests[0].Inputs
	require.Len(t, own, 1)
	require.Equal(t, "warehouses", own[0].Key)
	require.Equal(t, "acme/y@0.1.0", own[0].Owner)
	require.Equal(t, []string{"warehouses"}, own[0].Paths)
	require.EqualValues(t, 1, own[0].Default)
}

// put adds a module of plain texts to the closure.
func put(t *testing.T, c host.Closure, addr, ver string, files map[string]string) version.Module {
	t.Helper()

	mod, err := version.ParseModule(addr)
	require.NoError(t, err)

	parsed, err := version.Parse(ver)
	require.NoError(t, err)

	decoded := map[string]host.File{}

	for name, text := range files {
		file, err := host.NewFile(name, []byte(text))
		require.NoError(t, err)

		decoded[name] = file
	}

	c.Put(mod, parsed, decoded)

	return mod
}

// An input a dependency declares takes its words from the dependency: the
// package that uses it names only what it declares itself.
func TestTextsOfADependency(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		libEN       string
		missing     bool
		packageWord string // the package's own word for the dependency's input
	}{
		{
			name:    "the dependency has the text",
			libEN:   `{"inputs.image": "The image", "hints.image": "Where it comes from"}`,
			missing: false,
		},
		{name: "no package has the text", libEN: `{}`, missing: true},
		// The package's own word does not stand in for the owner's.
		{
			name: "only the package has the text, the dependency has none", libEN: `{}`, missing: true,
			packageWord: "The package's word",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			c := host.Closure{}
			put(t, c, "acme/lib@v0", "0.1.0", map[string]string{
				"pack.star":       `pack(name = "acme/lib", version = "0.1.0", abi = 1, exports = ["lib.star"], locales = "locales")`,
				"lib.star":        "load(\"@test\", \"input\")\nimage = input.string(\"image\", default = \"x\")\n",
				"locales/en.json": tc.libEN,
				"locales/ru.json": `{"inputs.image": "Образ"}`,
			})
			mod := put(t, c, "acme/y@v0", "0.1.0", map[string]string{
				"pack.star": `pack(name = "acme/y", version = "0.1.0", abi = 1, exports = ["y.star"], ` +
					`deps = {"acme/lib@v0": "0.1.0"}, locales = "locales")`,
				"y.star": `load("@test", "test", "step")
load("acme/lib@v0/lib.star", "image")
s_run = step("run")
def stand(i, env):
    return []
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
y = test("y", inputs = [image], steps = [s_run], stand = stand, run = run)
`,
				"locales/en.json": `{"tests.y": "Y", "steps.run": "Run"}`,
				"locales/ru.json": `{"tests.y": "Y", "steps.run": "Запуск"}`,
			})
			if tc.packageWord != "" {
				word, fileErr := host.NewFile("locales/en.json",
					[]byte(`{"tests.y": "Y", "steps.run": "Run", "inputs.image": "`+tc.packageWord+`"}`))
				require.NoError(t, fileErr)
				c["acme/y@v0"].Files["locales/en.json"] = word
			}

			res, err := host.New(nil, host.Limits{}, nil).Evaluate(context.Background(), c, mod)
			require.NoError(t, err)

			var owner any
			missing := false
			for _, d := range res.Diagnostics {
				if d.Code == check.CodeTextMissing && d.Params["key"] == "inputs.image" {
					missing, owner = true, d.Params["owner"]
				}
			}
			require.Equal(t, tc.missing, missing, "%+v", res.Diagnostics)
			if tc.packageWord != "" {
				require.Equal(t, "acme/lib@0.1.0", owner, "the text is asked of the package that declares the input")
			}

			// The manifest names the package that declared the input and the
			// paths of its words: a reader takes them from that package.
			require.Equal(t, []abi.InputM{{
				Key: "image", Kind: "string", Default: "x", Owner: "acme/lib@0.1.0", Paths: []string{"image"},
			}}, res.Tests[0].Inputs)
		})
	}
}
