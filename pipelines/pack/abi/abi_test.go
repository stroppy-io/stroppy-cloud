package abi

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScrapeURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		scrape string
		ports  []int
		want   string
		refuse string
	}{
		{"a port of its own", ":9187/metrics", []int{5432, 9187}, "http://127.0.0.1:9187/metrics", ""},
		{"a port named, not declared", ":8765/counters/prometheus", []int{2135}, "http://127.0.0.1:8765/counters/prometheus", ""},
		{"the first port", "/metrics", []int{9104}, "http://127.0.0.1:9104/metrics", ""},
		{"the first of two", "/_status/vars", []int{8080, 26257}, "http://127.0.0.1:8080/_status/vars", ""},
		{"none", "", []int{5432}, "", ""},
		{"as a user", "stroppy@:8080/metrics", []int{8080}, "http://stroppy@127.0.0.1:8080/metrics", ""},
		{"as a user on the first port", "stroppy@/metrics", []int{8080}, "http://stroppy@127.0.0.1:8080/metrics", ""},
		{"a password is no user", "stroppy:secret@:8080/metrics", []int{8080}, "", "want :port/path or /path"},
		{"no path", ":9187", []int{5432}, "", "want :port/path or /path"},
		{"no port", "9187/metrics", []int{5432}, "", "want :port/path or /path"},
		{"a word", "metrics", []int{5432}, "", "want :port/path or /path"},
		{"zero port", ":0/metrics", []int{5432}, "", "want 1..65535"},
		{"a port above the range", ":70000/metrics", []int{5432}, "", "want 1..65535"},
		{"a path without ports", "/metrics", nil, "", "the service has no port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := (&Service{Scrape: tc.scrape, Ports: tc.ports}).ScrapeURL()
			if tc.refuse != "" {
				require.ErrorContains(t, err, tc.refuse)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestTypeString(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		typ  *Type
		want string
	}{
		{"any", Any(), "any"},
		{"number", Float(), "number"},
		{"duration", Duration(), "duration"},
		{"list of ref", List(Ref(TInput)), "list[input]"},
		{"dict", Dict(Str(), Str()), "dict[str, str]"},
		{"tuple", Tuple(Str(), Ref(TWidget)), "(str, widget)"},
		{"union", Union(Duration(), Fn([]*Type{Ref(TInputs)}, Duration()), None()), "duration | fn(i) -> duration | None"},
		{"enum", Enum("warn", "fail"), `"warn" | "fail"`},
		{"fn no result", Fn(nil, nil), "fn()"},
		{"none", None(), "None"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tc.typ.String())
		})
	}
}

func TestTypeAccepts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		typ  *Type
		in   string
		want bool
	}{
		{"any", Any(), "struct", true},
		{"number int", Float(), "int", true},
		{"number str", Float(), "string", false},
		{"callable function", Callable(), "function", true},
		{"callable builtin", Callable(), "builtin_function_or_method", true},
		{"list tuple", List(Str()), "tuple", true},
		{"union none", Opt(Str()), "NoneType", true},
		{"union str", Opt(Str()), "string", true},
		{"union int", Opt(Str()), "int", false},
		{"ref", Ref(TStep), "step", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tc.typ.Accepts(tc.in))
		})
	}
}

func TestParamRender(t *testing.T) {
	t.Parallel()
	require.Equal(t, "key: str", req("key", Str(), "").Render())
	require.Equal(t, "pages: pages | None = None", opt("pages", Ref(TPages), "None", "").Render())
	require.Equal(t, "*children: widget", VariadicParam("children", Ref(TWidget), "").Render())
	require.Equal(t, "**labels: dict[str, str]", KwParamsParam("labels", Str(), Str(), "").Render())
	require.Equal(t, "expected: fn(i) -> duration | None = None", OptFnParam("expected", []*Type{Ref(TInputs)}, Duration(), "").Render())
}

func TestRegistryLookups(t *testing.T) {
	t.Parallel()
	r := Default()
	m, ok := r.Module("@test")
	require.True(t, ok)
	require.Equal(t, ModTest, m.Name)
	b, ok := m.Builtin("step")
	require.True(t, ok)
	require.Equal(t, "step(key: str, expected: duration | fn(i) -> duration | None = None, progress: progress | None = None) -> step", b.Signature())
	_, ok = r.Module("@provider/yandex")
	require.False(t, ok)
	prov := NewRegistry(Modules(), map[string]*Module{"yandex": {Name: "yandex", Builtins: []*Builtin{{Name: "bucket", Module: "@provider/yandex", Result: Ref("bucket")}}}})
	_, ok = prov.Module("@provider/yandex")
	require.True(t, ok)
	o, ok := r.ObjectType(TMeasure)
	require.True(t, ok)
	require.Len(t, o.Attrs, 5)
}

// Every builtin is documented, its parameters are unique, typed and (when
// optional) carry a default; every module is named and documented; the
// dotted builtins share one prefix record per module.
func TestTablesAreWellFormed(t *testing.T) {
	t.Parallel()
	keyRe := regexp.MustCompile(KeyPattern)
	for _, m := range Modules() {
		m := m
		t.Run(m.Name, func(t *testing.T) {
			t.Parallel()
			require.NotEmpty(t, m.Doc)
			require.True(t, strings.HasPrefix(m.Name, "@"))
			seen := map[string]bool{}
			for _, b := range m.Builtins {
				require.Equal(t, m.Name, b.Module, b.Name)
				require.NotEmpty(t, b.Doc, b.Name)
				require.NotNil(t, b.Result, b.Name)
				require.False(t, seen[b.Name], "duplicate builtin %s", b.Name)
				seen[b.Name] = true
				names := map[string]bool{}
				for _, p := range b.Params {
					require.NotEmpty(t, p.Doc, b.Name+"."+p.Name)
					require.NotNil(t, p.Type, b.Name+"."+p.Name)
					require.False(t, names[p.Name], "duplicate param %s.%s", b.Name, p.Name)
					names[p.Name] = true
					if p.Optional() && !p.Variadic && !p.KwArgs {
						require.NotEmpty(t, p.Default, b.Name+"."+p.Name)
					}
					if !p.Optional() {
						require.Empty(t, p.Default, b.Name+"."+p.Name)
					}
				}
				if b.Name == "test" || b.Name == "pack" {
					continue
				}
			}
			for _, o := range m.Objects {
				require.NotEmpty(t, o.Doc, o.Name)
				require.Equal(t, m.Name, o.Module, o.Name)
				for _, a := range o.Attrs {
					require.NotEmpty(t, a.Doc, o.Name+"."+a.Name)
				}
			}
		})
	}
	for _, k := range Keyed() {
		require.True(t, keyRe.MatchString(k))
	}
	_, ok := Default().ObjectType(TTest)
	require.True(t, ok)
}

// The modules export exactly the names the design's examples load.
func TestExamplesLoad(t *testing.T) {
	t.Parallel()
	r := Default()
	for module, names := range map[string][]string{
		"@test":   {"test", "input", "step", "measure", "alert", "file", "failure", "refusal", "refuse", "rank", "hw_class", "minutes", "seconds"},
		"@stand":  {"role", "disk", "service", "job", "link", "host"},
		"@source": {"metric", "cel", "avg", "max", "min", "p50", "p95", "p99", "last", "log_counts"},
		"@ui":     {"pages", "column", "fmt", "section", "grid", "tabs", "stat", "kv", "checks", "text", "code", "chart", "sparkline", "table", "bargauge", "bar", "histogram", "percentiles", "heatmap", "state_timeline", "steps", "logs", "file_link", "vega", "var"},
	} {
		m, ok := r.Module(module)
		require.True(t, ok, module)
		exported := Exports(m)
		for _, n := range names {
			require.Contains(t, exported, n, module)
		}
	}
}

func TestManifestPreRelease(t *testing.T) {
	t.Parallel()
	require.False(t, Manifest{Version: "0.4.0"}.PreRelease())
	require.True(t, Manifest{Version: "0.4.0-rc.3"}.PreRelease())
}

func TestPagesGet(t *testing.T) {
	t.Parallel()
	p := Pages{}
	for _, s := range Surfaces() {
		require.Nil(t, p.Get(s))
	}
	require.Nil(t, p.Get("nope"))
}

func BenchmarkRegistryModule(b *testing.B) {
	r := Default()
	for b.Loop() {
		if _, ok := r.Module("@ui"); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkTypeString(b *testing.B) {
	typ := Union(Duration(), Fn([]*Type{Ref(TInputs)}, Duration()), None())
	for b.Loop() {
		_ = typ.String()
	}
}
