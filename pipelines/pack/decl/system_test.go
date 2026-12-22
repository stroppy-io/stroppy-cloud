package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

func TestSystemOf(t *testing.T) {
	t.Parallel()

	inputs := builtins.NewObject(abi.TInputs, "", starlark.StringDict{
		"version": starlark.String("17"), "password": starlark.String("s3cr3t"),
	}, nil, nil, abi.Position{})
	declared := []*abi.Input{
		{Key: "version", Field: &schemapb.Schema_Field{Name: "version"}},
		{Key: "password", Field: &schemapb.Schema_Field{Name: "password", Secret: true}},
	}

	for _, tc := range []struct {
		name, system, refuse string
		want                 []SystemPart
	}{
		{"none", `None`, "", nil},
		{"the main part first", `{"Trino": "484", "Ranger": "2.9.0"}`, "", []SystemPart{{"Trino", "484"}, {"Ranger", "2.9.0"}}},
		{"a function of the inputs", `lambda i: {"PostgreSQL": i.version, "Patroni": 3}`, "", []SystemPart{{"PostgreSQL", "17"}, {"Patroni", "3"}}},
		{"no dict", `lambda i: ["Trino"]`, "want {name: version}", nil},
		{"a name of a number", `{1: "x"}`, "want {name: version}", nil},
		{"a secret is not there", `lambda i: {"PostgreSQL": i.password}`, "password", nil},
		{"a version of a structure", `lambda i: {"PostgreSQL": i}`, "got a version of i", nil},
		{"a long version", `{"PostgreSQL": "x" * 65}`, "too long", nil},
		{"an empty name", `{"": "x"}`, "has no name", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			thread := &starlark.Thread{Name: "system"}
			value, err := starlark.EvalOptions(&syntax.FileOptions{}, thread, "system.star", tc.system, nil)
			require.NoError(t, err)

			if value == starlark.None {
				value = nil
			}

			got, err := SystemOf(thread, &abi.Test{SystemParts: value, Inputs: declared}, inputs)
			if tc.refuse != "" {
				require.ErrorContains(t, err, tc.refuse)

				return
			}

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
