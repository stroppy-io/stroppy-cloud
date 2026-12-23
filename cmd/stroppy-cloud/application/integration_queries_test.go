//go:build integration

package application

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// A tenant's saved queries read what its runs recorded: a measure over the
// runs in a window, narrowed and grouped by what the runs were — the launch
// inputs that are no secrets among them.
func TestIntegrationTenantQueries(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	e.graphene.mu.Lock()
	e.graphene.speed = 10
	e.graphene.mu.Unlock()
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	// Two runs of the test with two warehouses and one with five.
	byWarehouses := map[string][]uuid.UUID{}
	for _, warehouses := range []int{2, 2, 5} {
		var receipt struct {
			ID uuid.UUID `json:"id"`
		}
		e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
			"test": slug + "/x@0.1.0", "bind": fixtureBind(), "inputs": map[string]int{"warehouses": warehouses},
			"provider_profile_id": profileID,
		}, tok), http.StatusCreated, &receipt)
		require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID.String(), 60*time.Second).Status)
		size := strconv.Itoa(warehouses)
		byWarehouses[size] = append(byWarehouses[size], receipt.ID)
	}

	t.Run("the builder's choice", func(t *testing.T) {
		var measures struct {
			Data []struct {
				Measure string `json:"measure"`
				Test    string `json:"test"`
				Unit    string `json:"unit"`
				Better  string `json:"better"`
				Rows    int    `json:"rows"`
				Version string `json:"version"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, base+"/queries:measures", nil, tok), http.StatusOK, &measures)
		// The release names the measure and the test in its words.
		require.Contains(t, measures.Data, struct {
			Measure string `json:"measure"`
			Test    string `json:"test"`
			Unit    string `json:"unit"`
			Better  string `json:"better"`
			Rows    int    `json:"rows"`
			Version string `json:"version"`
		}{"tps", slug + "/x", "reqps", "higher", 3, "0.1.0"})

		var catalog struct {
			Measure struct {
				Unit   string `json:"unit"`
				Better string `json:"better"`
				Rows   int    `json:"rows"`
			} `json:"measure"`
			Inputs []string `json:"inputs"`
			Labels []string `json:"labels"`
			Values map[string][]struct {
				Value string `json:"value"`
				Rows  int    `json:"rows"`
			} `json:"values"`
			Truncated bool `json:"truncated"`
		}
		e.want(e.req(http.MethodPost, base+"/queries:catalog", map[string]any{
			"measure": "tps", "window": "all", "dimensions": []string{"input.warehouses", "provider"},
		}, tok), http.StatusOK, &catalog)
		require.Equal(t, "reqps", catalog.Measure.Unit)
		require.Equal(t, "higher", catalog.Measure.Better)
		require.Equal(t, 3, catalog.Measure.Rows)
		require.Equal(t, []string{"warehouses"}, catalog.Inputs)
		require.Empty(t, catalog.Labels)
		require.Equal(t, []struct {
			Value string `json:"value"`
			Rows  int    `json:"rows"`
		}{{"2", 2}, {"5", 1}}, catalog.Values["input.warehouses"])

		e.problem(e.req(http.MethodPost, base+"/queries:catalog", map[string]any{
			"measure": "tps", "window": "all", "dimensions": []string{"nope"},
		}, tok), http.StatusUnprocessableEntity, "invalid", "query_dimension_invalid")
	})

	type group struct {
		Key       map[string]string `json:"key"`
		Value     float64           `json:"value"`
		Median    float64           `json:"median"`
		Runs      int               `json:"runs"`
		LastRunAt string            `json:"last_run_at"`
		RunID     uuid.UUID         `json:"run_id"`
	}
	var answer struct {
		Measure   string   `json:"measure"`
		Unit      string   `json:"unit"`
		Better    string   `json:"better"`
		Aggregate string   `json:"aggregate"`
		Columns   []string `json:"columns"`
		Rows      []group  `json:"rows"`
	}
	execute := func(spec map[string]any) *struct {
		Measure   string   `json:"measure"`
		Unit      string   `json:"unit"`
		Better    string   `json:"better"`
		Aggregate string   `json:"aggregate"`
		Columns   []string `json:"columns"`
		Rows      []group  `json:"rows"`
	} {
		e.want(e.req(http.MethodPost, base+"/queries:execute", spec, tok), http.StatusOK, &answer)
		return &answer
	}

	t.Run("a query by what the runs were given", func(t *testing.T) {
		result := execute(map[string]any{
			"measure": "tps", "aggregate": "best", "window": "all", "rows": []string{"input.warehouses"},
		})
		require.Equal(t, "tps", result.Measure)
		require.Equal(t, "reqps", result.Unit)
		require.Equal(t, "higher", result.Better)
		require.Equal(t, []string{"input.warehouses"}, result.Columns)
		require.Len(t, result.Rows, 2)
		for _, row := range result.Rows {
			require.InDelta(t, 42, row.Value, 0)
			require.InDelta(t, 42, row.Median, 0)
			require.Contains(t, byWarehouses, row.Key["input.warehouses"])
			require.Len(t, byWarehouses[row.Key["input.warehouses"]], row.Runs, "the runs of this warehouse count")
			require.Contains(t, byWarehouses[row.Key["input.warehouses"]], row.RunID, "the run that holds the value")
			require.NotEmpty(t, row.LastRunAt)
		}

		// A filter keeps one group; a fact no run has keeps none.
		one := execute(map[string]any{
			"measure": "tps", "aggregate": "latest", "window": "7d", "rows": []string{"input.warehouses"},
			"where": map[string]any{"input.warehouses": []string{"5"}},
		})
		require.Len(t, one.Rows, 1)
		require.Equal(t, 1, one.Rows[0].Runs)
		require.Equal(t, byWarehouses["5"][0], one.Rows[0].RunID)

		none := execute(map[string]any{
			"measure": "tps", "aggregate": "best", "window": "all", "where": map[string]any{"region": []string{"nowhere"}},
		})
		require.Empty(t, none.Rows)

		// A spec the query cannot answer is refused before anything is read;
		// a test nobody ran answers nothing.
		for _, spec := range []map[string]any{
			{"aggregate": "best", "window": "all"},
			{"measure": "tps", "aggregate": "best", "window": "2h"},
			{"measure": "tps", "aggregate": "best", "window": "all", "rows": []string{"nope"}},
		} {
			e.problem(
				e.req(http.MethodPost, base+"/queries:execute", spec, tok), http.StatusUnprocessableEntity, "invalid",
			)
		}

		empty := execute(map[string]any{
			"measure": "tps", "aggregate": "best", "window": "all", "test": slug + "/nope",
		})
		require.Empty(t, empty.Rows)
	})

	t.Run("a saved query", func(t *testing.T) {
		spec := map[string]any{
			"measure": "tps", "aggregate": "median", "window": "30d", "rows": []string{"input.warehouses"},
			"where": map[string]any{"provider": []string{"yc"}},
		}
		var saved struct {
			ID        uuid.UUID `json:"id"`
			Name      string    `json:"name"`
			CreatedAt string    `json:"created_at"`
			Spec      struct {
				Measure   string              `json:"measure"`
				Aggregate string              `json:"aggregate"`
				Window    string              `json:"window"`
				Rows      []string            `json:"rows"`
				Where     map[string][]string `json:"where"`
			} `json:"spec"`
		}
		e.want(e.req(http.MethodPost, base+"/queries", map[string]any{
			"name": "  By warehouses  ", "description": "the usual cut", "spec": spec,
		}, tok), http.StatusCreated, &saved)
		require.Equal(t, "By warehouses", saved.Name)
		require.NotEqual(t, uuid.Nil, saved.ID)
		require.Equal(t, "tps", saved.Spec.Measure)
		require.Equal(t, "median", saved.Spec.Aggregate)
		require.Equal(t, []string{"input.warehouses"}, saved.Spec.Rows)
		require.Equal(t, map[string][]string{"provider": {"yc"}}, saved.Spec.Where)

		e.problem(e.req(http.MethodPost, base+"/queries", map[string]any{
			"name": "broken", "spec": map[string]any{"measure": "tps"},
		}, tok), http.StatusUnprocessableEntity, "invalid")

		path := base + "/queries/" + saved.ID.String()
		var listed struct {
			Items []struct {
				ID   uuid.UUID `json:"id"`
				Name string    `json:"name"`
			} `json:"items"`
		}
		e.want(e.req(http.MethodGet, base+"/queries", nil, tok), http.StatusOK, &listed)
		require.Equal(t, []uuid.UUID{saved.ID}, []uuid.UUID{listed.Items[0].ID})

		e.want(e.req(http.MethodPut, path, map[string]any{"name": "By size", "spec": spec}, tok), http.StatusOK, &saved)
		require.Equal(t, "By size", saved.Name)

		var got struct {
			Name string `json:"name"`
		}
		e.want(e.req(http.MethodGet, path, nil, tok), http.StatusOK, &got)
		require.Equal(t, "By size", got.Name)

		e.want(e.req(http.MethodDelete, path, nil, tok), http.StatusNoContent, nil)
		e.problem(e.req(http.MethodGet, path, nil, tok), http.StatusNotFound, "not_found", "query_not_found")
	})
}
