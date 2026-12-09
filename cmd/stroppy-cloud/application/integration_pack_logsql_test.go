//go:build integration

package application

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// LogsQL is validated by VictoriaLogs itself: a package with a logs query
// publishes against the suite's real store, its syntax error comes back
// as the diagnostic with the instance's message, and a store that cannot
// be asked refuses the publish with that cause.

// logsPack is the manifest: the package lives in its tenant's scope.
const logsPack = `pack(name = "%s/logs", version = "0.1.0", abi = 1, deps = {}, exports = ["logs.star"], locales = "locales")`

// logsSrc is a test with one measure over a logs query.
const logsSrc = `
errors = measure("errors", unit = "count", better = "lower", series = log_counts(%s))
s_run = step("run")
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
l = test("l", inputs = [], stand = stand, steps = [s_run], measures = [errors], run = run)
`

var logsLocales = map[string]string{
	"en": `{"tests.l":"l","steps.run":"r","measures.errors":"e"}`,
	"ru": `{"tests.l":"l","steps.run":"r","measures.errors":"e"}`,
}

// logsFiles is the package of the tenant with the given LogsQL query
// (quoted for Starlark).
func logsFiles(tenantSlug, query string) map[string][]byte {
	return map[string][]byte{
		"pack.star":       []byte(fmt.Sprintf(logsPack, tenantSlug)),
		"logs.star":       []byte(fmt.Sprintf(logsSrc, fmt.Sprintf("%q", query))),
		"locales/en.json": []byte(logsLocales["en"]),
		"locales/ru.json": []byte(logsLocales["ru"]),
	}
}

// logsTenants numbers the tenants of the publishes (the name is short).
var logsTenants atomic.Int32

// publishLogs publishes the package for a fresh tenant and answers the outcome.
func publishLogs(t *testing.T, e *e2e, query string) packRelease {
	t.Helper()

	owner := e.person("dev@acropack.test", "Dev")
	// A tenant per call: the package is published once per tenant, and a
	// version is immutable.
	ten := e.tenant(owner, fmt.Sprintf("Acropack %d", logsTenants.Add(1)))
	tok := e.token(owner, ten)

	var res packRelease
	e.want(
		e.req("POST", "/api/v1/t/"+ten.Slug+"/packs:publish", publishBody(t, ten.Slug+"/logs", logsFiles(ten.Slug, query)), tok),
		200, &res,
	)

	return res
}

func TestIntegrationPublishLogsQL(t *testing.T) {
	e := e2eServer(t)

	t.Run("a valid query publishes", func(t *testing.T) {
		res := publishLogs(t, e, `error | stats count()`)
		require.True(t, res.OK, "%+v", res)
		require.Empty(t, res.Diagnostics, "%+v", res)
		require.True(t, strings.HasSuffix(res.Address, "/logs@0.1.0"), "%s", res.Address)
	})

	t.Run("a syntax error is VictoriaLogs' message at the query", func(t *testing.T) {
		res := publishLogs(t, e, `error | nosuch count()`)
		require.False(t, res.OK, "%+v", res)
		require.Equal(t, "the publication checks failed", res.Error)

		found := false
		for _, diag := range res.Diagnostics {
			if diag.Code == "query_invalid" {
				found = true
				require.Equal(t, "logs.star", diag.File)
				require.Positive(t, diag.Line)
				require.Contains(t, diag.Message, "logs query:")
				require.NotEmpty(t, diag.Message[len("logs query:"):])
			}
		}
		require.True(t, found, "no query_invalid diagnostic: %+v", res.Diagnostics)
	})
}

func TestIntegrationPublishLogsQLUnreachable(t *testing.T) {
	// A closed port: the checks cannot ask, and the publish says so instead
	// of passing on trust.
	e := e2eServerWith(t, e2eOptions{VictoriaLogsURL: "http://127.0.0.1:1"})

	res := publishLogs(t, e, `error | stats count()`)
	require.False(t, res.OK, "%+v", res)
	require.Contains(t, res.Error, "the publication checks could not run")
	require.Contains(t, res.Error, "VictoriaLogs is unreachable")

	found := false
	for _, diag := range res.Diagnostics {
		if diag.Code == "query_invalid" && diag.Message != "" {
			found = true
			require.Contains(t, diag.Message, "not validated")
		}
	}
	require.True(t, found, "no unchecked diagnostic: %+v", res.Diagnostics)
}
