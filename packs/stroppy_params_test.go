package packs_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The parameters of stroppy's scripts come from the release itself:
// `stroppy probe -o json` of the image std pins, saved as
// testdata/stroppy-probe.json, renders std@v0/stroppy_params.star. A new
// release: save its probe, then run this test with STROPPY_PARAMS_UPDATE=1.
const (
	probeFile  = "testdata/stroppy-probe.json"
	paramsFile = "stroppy/std@v0/stroppy_params.star"
)

type probeConstraint struct {
	Kind  string `json:"kind"`
	Value any    `json:"value"`
}

type probeParam struct {
	Name        string            `json:"name"`
	Scope       string            `json:"scope"`
	Type        string            `json:"type"`
	Default     any               `json:"default"`
	Constraints []probeConstraint `json:"constraints"`
}

type probeMode struct {
	Name      string   `json:"name"`
	Available bool     `json:"available"`
	Nodes     []string `json:"nodes"`
}

type probeWorkload struct {
	Name   string       `json:"name"`
	Params []probeParam `json:"params"`
	Steps  []struct {
		Name string `json:"name"`
	} `json:"steps"`
	Graphs []struct {
		Modes []probeMode `json:"modes"`
	} `json:"graphs"`
}

type probe struct {
	Workloads []probeWorkload `json:"workloads"`
}

func TestStroppyParamsGenerated(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(probeFile)
	require.NoError(t, err)

	var p probe

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&p))

	got := renderParams(t, p)
	if os.Getenv("STROPPY_PARAMS_UPDATE") == "1" {
		require.NoError(t, os.WriteFile(paramsFile, []byte(got), 0o600))
	}

	want, err := os.ReadFile(paramsFile)
	require.NoError(t, err)
	require.Equal(t, string(want), got, "regenerate: STROPPY_PARAMS_UPDATE=1 go test ./packs -run TestStroppyParamsGenerated")
}

func renderParams(t *testing.T, p probe) string {
	t.Helper()

	var b strings.Builder

	b.WriteString("# Generated from `stroppy probe -o json` (packs/testdata/stroppy-probe.json)\n" +
		"# by packs/stroppy_params_test.go. Do not edit: regenerate.\n#\n" +
		"# WORKLOADS[script]: params, the workload-scope parameters as stroppy\n" +
		"# declares them (name, type, default, min, max, choices); steps, the\n" +
		"# steps of the default graph; modes, the steps of each available mode.\n" +
		"WORKLOADS = {\n")

	workloads := slices.Clone(p.Workloads)
	slices.SortFunc(workloads, func(a, c probeWorkload) int { return strings.Compare(a.Name, c.Name) })

	for _, w := range workloads {
		fmt.Fprintf(&b, "    %s: {\n        \"params\": [\n", strconv.Quote(w.Name))

		for _, param := range w.Params {
			if param.Scope == "workload" {
				fmt.Fprintf(&b, "            {%s},\n", strings.Join(paramFields(t, w.Name, param), ", "))
			}
		}

		steps := make([]string, 0, len(w.Steps))
		for _, s := range w.Steps {
			steps = append(steps, strconv.Quote(s.Name))
		}

		fmt.Fprintf(&b, "        ],\n        \"steps\": [%s],\n        \"modes\": {%s},\n    },\n",
			strings.Join(steps, ", "), strings.Join(modes(w), ", "))
	}

	b.WriteString("}\n")

	return b.String()
}

func paramFields(t *testing.T, workload string, param probeParam) []string {
	t.Helper()

	fields := []string{
		`"name": ` + strconv.Quote(param.Name),
		`"type": ` + strconv.Quote(param.Type),
		`"default": ` + starValue(t, param.Default),
	}

	for _, c := range param.Constraints {
		switch c.Kind {
		case "min", "max":
			if c.Value != nil {
				fields = append(fields, strconv.Quote(c.Kind)+": "+starValue(t, c.Value))
			}
		case "one-of":
			fields = append(fields, `"choices": `+starValue(t, c.Value))
		default:
			t.Fatalf("%s %s: constraint %q is not rendered", workload, param.Name, c.Kind)
		}
	}

	return fields
}

func modes(w probeWorkload) []string {
	var out []string

	for _, g := range w.Graphs {
		for _, m := range g.Modes {
			if !m.Available {
				continue
			}

			nodes := make([]string, 0, len(m.Nodes))
			for _, n := range m.Nodes {
				nodes = append(nodes, strconv.Quote(n))
			}

			out = append(out, strconv.Quote(m.Name)+": ["+strings.Join(nodes, ", ")+"]")
		}
	}

	return out
}

// starValue renders a JSON scalar as a Starlark literal.
func starValue(t *testing.T, v any) string {
	t.Helper()

	switch value := v.(type) {
	case nil:
		return "None"
	case bool:
		if value {
			return "True"
		}

		return "False"
	case json.Number:
		return value.String()
	case string:
		return strconv.Quote(value)
	case []any:
		items := make([]string, 0, len(value))
		for _, item := range value {
			items = append(items, starValue(t, item))
		}

		return "[" + strings.Join(items, ", ") + "]"
	default:
		t.Fatalf("value %v of type %T is not rendered", v, v)

		return ""
	}
}
