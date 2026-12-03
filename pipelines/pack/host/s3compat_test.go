package host_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The real acme/s3-compat has inputs without a default (the S3 server under
// test): publication checks what it can without them — the stand on the
// defaults is left to the launch — and the package publishes.
func TestRequiredInputsPublish(t *testing.T) {
	t.Parallel()

	mod, err := version.ParseModule("acme/s3-compat@v0")
	require.NoError(t, err)

	root := filepath.Join("..", "..", "..", "packs")
	dir := filepath.Join(root, "acme", "s3-compat@v0")
	files, err := resolve.ReadDir(dir)
	require.NoError(t, err)

	result, err := resolve.Resolve(context.Background(), resolve.DirSource{Root: root}, mod, files, nil)
	require.NoError(t, err)

	res, err := host.New(nil, host.Limits{}, nil).Evaluate(context.Background(), result.Closure, mod)
	require.NoError(t, err)

	for _, d := range res.Diagnostics {
		require.NotContains(t, d.Message, "defaults do not validate", "%s:%d: %s", d.File, d.Line, d.Message)
		require.NotEqual(t, check.SevError, d.Severity, "%s:%d: %s", d.File, d.Line, d.Message)
	}

	require.Len(t, res.Tests, 1, "the test is declared")
}

// A required input keeps the static checks: a missing text is still found.
func TestRequiredInputsKeepTheStaticChecks(t *testing.T) {
	t.Parallel()

	mod, _ := version.ParseModule("acme/y@v0")
	ver, _ := version.Parse("0.1.0")

	files := map[string]string{
		"pack.star": `pack(name = "acme/y", version = "0.1.0", abi = 1, exports = ["y.star"], locales = "locales")`,
		"y.star": `load("@test", "test", "input", "step", "failure")
image = input.string("image")
s_run = step("run")
failed = failure("failed")
def stand(i, env):
    return []
def run(ctx, i, st):
    ctx.fail(failed)
y = test("y", inputs = [image], steps = [s_run], failures = [failed], stand = stand, run = run)
`,
		"locales/en.json": `{"tests.y": "Y", "inputs.image": "The image"}`,
		"locales/ru.json": `{"tests.y": "Y"}`,
	}
	c := host.Closure{}
	decoded := map[string]host.File{}
	for name, text := range files {
		file, err := host.NewFile(name, []byte(text))
		require.NoError(t, err)
		decoded[name] = file
	}
	c.Put(mod, ver, decoded)

	res, err := host.New(nil, host.Limits{}, nil).Evaluate(context.Background(), c, mod)
	require.NoError(t, err)

	var missingText bool
	for _, d := range res.Diagnostics {
		t.Logf("%q:%d: %s %s", d.File, d.Line, d.Code, d.Message)
		require.NotContains(t, d.Message, "defaults do not validate", d.Message)
		if d.Code == check.CodeTextMissing && d.File == "y.star" {
			missingText = true
		}
	}
	require.True(t, missingText, "the static checks run: steps.run has no text")
}
