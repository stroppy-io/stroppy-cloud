//go:build integration

package application

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

// The Metrics tab of a run is its explorer, and the test says what it opens
// with: its picks come with the metric names, each with its word in the
// language asked, and each reads as the explorer reads a metric — a name by
// its labels, a declared expression as it is.
func TestE2EPackRunMetricPicks(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	expression := `label_replace(sum(rate(stroppy_terminal_errors_total[1m])), "errors", "terminal", "", "")`
	files := xFiles(t)
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte(`"acropack/x"`), []byte("\""+slug+"/m\""))
	files["x.star"] = []byte(`
load("@test", "test", "input", "step", "measure", "pick")
load("@source", "metric")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(1))
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(stroppy_tps)"))
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
    ctx.record({tps: 42})
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], run = run,
         metrics = [pick("tx", name = "stroppy_transactions_total", fn = "rate", by = ["tx_name"]),
                    pick("errors", expr = '` + expression + `')])
`)
	files["locales/en.json"] = []byte(`{"tests.x":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","metrics.tx":"Transactions per second","metrics.errors":"Errors per second"}`)
	files["locales/ru.json"] = []byte(`{"tests.x":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","metrics.tx":"Транзакций в секунду","metrics.errors":"Ошибок в секунду"}`)
	var published packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/m", files), tok), 200, &published)
	require.True(t, published.OK, "%+v", published)

	var receipt struct{ ID string }
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/m@v0/0.1.0/x", "inputs": map[string]int{"warehouses": 2}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), 201, &receipt)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID, 30*time.Second).Status)

	id := receipt.ID
	at := time.Now().UTC()
	window := url.Values{
		"start":  {at.Add(-5 * time.Minute).Format(time.RFC3339)},
		"end":    {at.Add(time.Minute).Format(time.RFC3339)},
		"locale": {"ru"},
	}

	// The picks come with the names, in the declared order, with their words.
	var names struct {
		Picks []struct {
			Key    string `json:"key"`
			Title  string `json:"title"`
			Source struct {
				Key  string   `json:"key"`
				Name string   `json:"name"`
				Expr string   `json:"expr"`
				Fn   string   `json:"fn"`
				By   []string `json:"by"`
			} `json:"source"`
		} `json:"picks"`
		Data []map[string]any `json:"data"`
	}
	e.want(e.req(http.MethodGet, base+"/runs/"+id+"/metrics:names?"+window.Encode(), nil, tok), 200, &names)
	require.Len(t, names.Picks, 2)
	require.Equal(t, "tx", names.Picks[0].Key)
	require.Equal(t, "Транзакций в секунду", names.Picks[0].Title)
	require.Equal(t, "stroppy_transactions_total", names.Picks[0].Source.Name)
	require.Equal(t, "rate", names.Picks[0].Source.Fn)
	require.Equal(t, []string{"tx_name"}, names.Picks[0].Source.By)
	require.Equal(t, "errors", names.Picks[1].Key)
	require.Equal(t, "Ошибок в секунду", names.Picks[1].Title)
	require.Equal(t, expression, names.Picks[1].Source.Expr)
	require.Empty(t, names.Picks[1].Source.Name, "an expression is no name")

	// A run that took no time has no window of its own: the explorer asks
	// for the minutes around it. The workload reports its transactions and
	// errors the way stroppy does, under the pipeline's labels of the run.
	stored, err := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx).ByID(e.ctx, uuid.MustParse(id))
	require.NoError(t, err)
	sample := func(name, labels string, value int, at time.Time) string {
		return fmt.Sprintf("%s{graphene_namespace=%q,graphene_run=%q,%s} %d %d\n",
			name, stored.GrapheneNamespace, stored.GrapheneID(), labels, value, at.Unix())
	}
	from, to := at.Add(-2*time.Minute), at.Add(-time.Minute)
	lines := strings.Join([]string{
		sample("stroppy_transactions_total", `tx_name="new_order"`, 10, from),
		sample("stroppy_transactions_total", `tx_name="new_order"`, 70, to),
		sample("stroppy_transactions_total", `tx_name="payment"`, 5, from),
		sample("stroppy_transactions_total", `tx_name="payment"`, 35, to),
		sample("stroppy_terminal_errors_total", "", 0, from),
		sample("stroppy_terminal_errors_total", "", 6, to),
	}, "")
	res, err := http.Post(victoriaMetricsURL+"/api/v1/import/prometheus", "text/plain", strings.NewReader(lines))
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode)

	lastOf := func(metric, expr, fn, by string) map[string]float64 {
		query := url.Values{"name": {metric}}
		for key, value := range map[string]string{"expr": expr, "fn": fn, "by": by} {
			if value != "" {
				query.Set(key, value)
			}
		}
		for key, value := range window {
			query.Set(key, value[0])
		}
		var out struct {
			Series []struct {
				Labels     map[string]string `json:"labels"`
				Aggregates map[string]any    `json:"aggregates"`
			} `json:"series"`
		}
		e.want(e.req(http.MethodGet, base+"/runs/"+id+"/metrics:series?"+query.Encode(), nil, tok), 200, &out)
		got := map[string]float64{}
		for _, s := range out.Series {
			if last, ok := s.Aggregates["last"].(float64); ok {
				got[s.Labels["tx_name"]+s.Labels["errors"]] = last
			}
		}
		return got
	}

	// The store shows a fresh sample a few seconds after it arrived.
	eventually(t, 60*time.Second, func() bool {
		return len(lastOf("stroppy_transactions_total", "", "rate", "tx_name")) == 2 && len(lastOf("errors", expression, "", "")) == 1
	})

	// A name is read with its settings; an expression, as it is, under any
	// key the explorer gives it.
	require.InDelta(t, 1.0, lastOf("stroppy_transactions_total", "", "rate", "tx_name")["new_order"], 0.2)
	require.InDelta(t, 0.5, lastOf("stroppy_transactions_total", "", "rate", "tx_name")["payment"], 0.2)
	require.InDelta(t, 0.1, lastOf("errors", expression, "", "")["terminal"], 0.05)
}
