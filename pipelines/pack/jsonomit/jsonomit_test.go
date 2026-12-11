package jsonomit_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/jsonomit"
)

// A report as stroppy writes one: a metric per query, each with its own
// histogram and a histogram per stream; a list of runs with their own members.
const report = `{
  "schema": 4, "status": "completed",
  "metrics": {
    "tpch_q1_duration": {"count": 4, "average": 12.5, "bounds": [1, 2], "bucket_counts": [1, 3],
      "series": [{"a": 1}, {"a": 2}]},
    "tps": {"total": 9007199254740993, "series": [{"b": "<x&y>"}]}
  },
  "runs": [{"name": "main", "secret": "s", "keep": 1}, {"name": "second", "keep": 2}],
  "nested": {"a": {"b": {"c": 1, "d": 2}}}
}`

func TestOmit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		patterns []string
		want     string
	}{
		{
			name: "nothing to omit is the file as it is", patterns: nil, want: report,
		},
		{
			name: "a member under a path", patterns: []string{"nested.a.b.c"},
			want: `{"nested":{"a":{"b":{"d":2}}},"runs":[{"keep":1,"name":"main","secret":"s"},{"keep":2,"name":"second"}],"metrics":{"tps":{"series":[{"b":"<x&y>"}],"total":9007199254740993},"tpch_q1_duration":{"average":12.5,"bounds":[1,2],"bucket_counts":[1,3],"count":4,"series":[{"a":1},{"a":2}]}},"schema":4,"status":"completed"}`,
		},
		{
			name:     "a member of every metric: the per-stream histograms go, the metric's own stay",
			patterns: []string{"metrics.*.series"},
			want:     `{"metrics":{"tps":{"total":9007199254740993},"tpch_q1_duration":{"average":12.5,"bounds":[1,2],"bucket_counts":[1,3],"count":4}},"nested":{"a":{"b":{"c":1,"d":2}}},"runs":[{"keep":1,"name":"main","secret":"s"},{"keep":2,"name":"second"}],"schema":4,"status":"completed"}`,
		},
		{
			name: "a member of every element of a list", patterns: []string{"runs.*.secret"},
			want: `{"metrics":{"tps":{"series":[{"b":"<x&y>"}],"total":9007199254740993},"tpch_q1_duration":{"average":12.5,"bounds":[1,2],"bucket_counts":[1,3],"count":4,"series":[{"a":1},{"a":2}]}},"nested":{"a":{"b":{"c":1,"d":2}}},"runs":[{"keep":1,"name":"main"},{"keep":2,"name":"second"}],"schema":4,"status":"completed"}`,
		},
		{
			name: "a path nothing has changes nothing", patterns: []string{"absent.deep.member", "metrics.*.absent"},
			want: `{"metrics":{"tps":{"series":[{"b":"<x&y>"}],"total":9007199254740993},"tpch_q1_duration":{"average":12.5,"bounds":[1,2],"bucket_counts":[1,3],"count":4,"series":[{"a":1},{"a":2}]}},"nested":{"a":{"b":{"c":1,"d":2}}},"runs":[{"keep":1,"name":"main","secret":"s"},{"keep":2,"name":"second"}],"schema":4,"status":"completed"}`,
		},
		{
			name: "several patterns", patterns: []string{"metrics.*.series", "nested.a.b.c", "runs.*.secret"},
			want: `{"metrics":{"tps":{"total":9007199254740993},"tpch_q1_duration":{"average":12.5,"bounds":[1,2],"bucket_counts":[1,3],"count":4}},"nested":{"a":{"b":{"d":2}}},"runs":[{"keep":1,"name":"main"},{"keep":2,"name":"second"}],"schema":4,"status":"completed"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := jsonomit.Omit([]byte(report), tc.patterns)
			require.NoError(t, err)
			if tc.patterns == nil {
				// As it is, not encoded again: the compact form is shorter.
				require.JSONEq(t, report, string(got))
				require.Len(t, got, len(report))

				return
			}
			require.JSONEq(t, tc.want, string(got))
			// What stays is byte for byte what it was: a big integer stays
			// exact and a text keeps its characters.
			for _, kept := range []string{`"total":9007199254740993`, `"<x&y>"`} {
				if strings.Contains(tc.want, kept) {
					require.Contains(t, string(got), kept)
				}
			}
		})
	}
}

func TestOmitRefusesWhatIsNotJSON(t *testing.T) {
	t.Parallel()

	_, err := jsonomit.Omit([]byte("plain text\n"), []string{"a.b"})
	require.ErrorContains(t, err, "not JSON")

	_, err = jsonomit.Omit([]byte(report), []string{"a..b", "a.*"})
	require.ErrorIs(t, err, jsonomit.ErrPattern, "an invalid pattern is refused, not ignored")
}

func TestValid(t *testing.T) {
	t.Parallel()

	for pattern, want := range map[string]bool{
		"metrics.*.series": true, "a": true, "runs.*.secret": true, "a-b_c.d": true, "a.1.b": true,
		"": false, "a.": false, ".a": false, "a..b": false, "a.*": false, "a.**.b": false, "a.b.c ": false, " a.b": false, "a..*": false,
	} {
		require.Equal(t, want, jsonomit.Valid(pattern), "%q", pattern)
	}
}

func BenchmarkOmit(b *testing.B) {
	paths := []string{"metrics.*.series"}

	for b.Loop() {
		out, err := jsonomit.Omit([]byte(report), paths)
		if err != nil {
			b.Fatal(err)
		}

		benchOmit = out
	}
}

var benchOmit []byte

func BenchmarkValid(b *testing.B) {
	for b.Loop() {
		benchValid = jsonomit.Valid("metrics.*.series")
	}
}

var benchValid bool
