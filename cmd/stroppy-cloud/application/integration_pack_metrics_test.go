//go:build integration

package application

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

// The Metrics tab's page is the test's own. Its lines are told apart by
// what the store says of them: a measure's series by the measure, a metric
// expression by the labels the store returns.
func TestE2EPackMetricsPageNamesItsLines(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	files := xFiles()
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte(`"acropack/x"`), []byte("\""+slug+"/m\""))
	files["x.star"] = []byte(`
load("@test", "test", "input", "step", "measure")
load("@source", "metric")
load("@ui", "pages", "section", "chart", "grid")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(1))
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(stroppy_tps)"))
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
    ctx.record({tps: 42})
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], run = run,
         pages = pages(metrics = grid(
             section("metrics_rate", chart(tps.series())),
             section("metrics_tx", chart(metric('sum by (tx_name) (stroppy_transactions_total)'))),
             **{"cols": 2})))
`)
	files["locales/en.json"] = []byte(`{"tests.x":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","sections.metrics_rate":"rate","sections.metrics_tx":"transactions"}`)
	files["locales/ru.json"] = []byte(`{"tests.x":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","sections.metrics_rate":"скорость","sections.metrics_tx":"транзакции"}`)
	var published packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/m", files), tok), 200, &published)
	require.True(t, published.OK, "%+v", published)

	var receipt struct{ ID string }
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/m@v0/0.1.0/x", "inputs": map[string]int{"warehouses": 2}, "provider_profile_id": profileID,
	}, tok), 201, &receipt)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID, 30*time.Second).Status)

	type field struct {
		Name   string            `json:"name"`
		Unit   string            `json:"unit"`
		Labels map[string]string `json:"labels"`
		Values []float64         `json:"values"`
	}
	var page struct {
		Widget struct {
			Kind string `json:"kind"`
		} `json:"widget"`
		Range *struct {
			Start time.Time `json:"start"`
			End   time.Time `json:"end"`
		} `json:"range"`
		Texts  map[string]string `json:"texts"`
		Frames []struct {
			Source struct {
				Kind string `json:"kind"`
			} `json:"source"`
			Frames []struct {
				Name   string  `json:"name"`
				Fields []field `json:"fields"`
			} `json:"frames"`
		} `json:"frames"`
	}
	// A run that took no time has no window of its own: the tab asks for
	// the minutes around it, and the page says which window it applied.
	id := receipt.ID
	at := time.Now().UTC()
	request := map[string]string{
		"locale": "ru",
		"start":  at.Add(-5 * time.Minute).Format(time.RFC3339),
		"end":    at.Add(time.Minute).Format(time.RFC3339),
	}
	e.want(e.req(http.MethodPost, base+"/runs/"+id+"/pages/metrics:render", request, tok), 200, &page)
	require.NotNil(t, page.Range, "the page says over which window it was read")

	// The workload reports its transactions the way stroppy does: under the
	// pipeline's labels of the run, inside its window.
	stored, err := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx).ByID(e.ctx, uuid.MustParse(id))
	require.NoError(t, err)
	transaction := func(name string, count int, at time.Time) string {
		return fmt.Sprintf("stroppy_transactions_total{graphene_namespace=%q,graphene_run=%q,tx_name=%q} %d %d\n",
			stored.GrapheneNamespace, stored.GrapheneID(), name, count, at.Unix())
	}
	lines := transaction("new_order", 10, page.Range.End.Add(-2*time.Second)) +
		transaction("payment", 7, page.Range.End.Add(-time.Second))
	res, err := http.Post(victoriaMetricsURL+"/api/v1/import/prometheus", "text/plain", strings.NewReader(lines))
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode)

	// The store shows a fresh sample a few seconds after it arrived.
	eventually(t, 60*time.Second, func() bool {
		page.Frames = nil
		e.want(e.req(http.MethodPost, base+"/runs/"+id+"/pages/metrics:render", request, tok), 200, &page)

		return len(page.Frames) == 2 && len(page.Frames[1].Frames) == 2
	})

	require.Equal(t, "grid", page.Widget.Kind)
	require.Equal(t, "транзакции", page.Texts["sections.metrics_tx"], "the page speaks the language asked")
	// The measure's series is named as the measure, with its unit.
	rate := page.Frames[0].Frames[0]
	require.Equal(t, "tps", rate.Name)
	require.Equal(t, field{Name: "tps", Unit: "reqps"}, field{Name: rate.Fields[1].Name, Unit: rate.Fields[1].Unit})
	require.NotEmpty(t, rate.Fields[1].Values)
	// The expression's lines are told apart by their own labels.
	byName := map[string]map[string]string{}
	for _, frame := range page.Frames[1].Frames {
		for _, f := range frame.Fields {
			if f.Name == "value" {
				byName[f.Labels["tx_name"]] = f.Labels
			}
		}
	}
	require.Equal(t, map[string]map[string]string{
		"new_order": {"tx_name": "new_order"},
		"payment":   {"tx_name": "payment"},
	}, byName)
}
