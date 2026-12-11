package host

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A closure travels to a run as one result of an activity: a package too
// large to travel is refused by the publication checks, not by the run that
// could not start. The fixtures of the package's tests never travel, so
// they are not counted.
func TestClosureSizeIsCheckedAtPublication(t *testing.T) {
	t.Parallel()

	evaluate := func(t *testing.T, name string) []check.Diagnostic {
		t.Helper()

		c := closure(t)
		c[pkg().String()].Files[name] = file(t, strings.Repeat("x", spec.MaxClosureBytes))

		res, err := New(nil, Limits{MaxSteps: 1_000_000, Timeout: time.Minute}, nil).Evaluate(context.Background(), c, pkg())
		require.NoError(t, err)

		return res.Diagnostics
	}

	diags := evaluate(t, "data/big.bin")
	found := diags[slices.Index(codes(diags), check.CodeClosureTooLarge)]
	require.Equal(t, check.SevError, found.Severity)
	require.Equal(t, PackFile, found.File)
	require.Equal(t, strconv.Itoa(spec.MaxClosureBytes), found.Params["limit"])

	bytes, err := strconv.Atoi(found.Params["bytes"])
	require.NoError(t, err)
	require.Greater(t, bytes, spec.MaxClosureBytes)

	require.NotContains(t, codes(evaluate(t, "testdata/golden.json")), check.CodeClosureTooLarge)
}

// ModuleFiles is the rule over files a client already holds: a testdata
// directory at any depth, and only that name.
func TestModuleFiles(t *testing.T) {
	t.Parallel()

	got := ModuleFiles(map[string]File{
		"pack.star": {}, "testdata/golden.json": {}, "sub/testdata/drop.json": {}, "sub/keep.json": {}, "testdatax/keep.json": {},
	})

	names := make([]string, 0, len(got))
	for name := range got {
		names = append(names, name)
	}

	slices.Sort(names)
	require.Equal(t, []string{"pack.star", "sub/keep.json", "testdatax/keep.json"}, names)
}
