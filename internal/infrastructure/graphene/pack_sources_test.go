package graphene

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// A page's chart tells its lines apart by labels: the metric's own, and
// `machine` and `container` for the series the pipeline stamps on its own.
func TestMetricFramesKeepLabels(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"status":"success","data":{"result":[
		{"metric":{"__name__":"rate","graphene.agent":"runner-1","tx":"new_order","scope.name":"x"},"values":[[1700000000,"1.5"]]},
		{"metric":{"__name__":"cpu","graphene.agent":"db-1","graphene.entity":"docker/run-1-db-1-postgres","service.name":"graphene-pipeline"},"values":[[1700000000,"12"]]}
	]}}`)

	frames, err := metricFrames(raw, "run-1")

	require.NoError(t, err)
	require.Len(t, frames, 2)
	require.Equal(t, "runner-1", frames[0].Name)
	require.Equal(t, map[string]string{"tx": "new_order", "machine": "runner-1"}, frames[0].Fields[1].Labels)
	require.Equal(t, map[string]string{"machine": "db-1", "container": "db-1-postgres"}, frames[1].Fields[1].Labels)
	require.Equal(t, []any{float64(1700000000000)}, frames[0].Fields[0].Values)
	require.Equal(t, []any{float64(1.5)}, frames[0].Fields[1].Values)
}

// A series of another run's container is no container of this one.
func TestMetricFramesNameNoForeignContainer(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"status":"success","data":{"result":[
		{"metric":{"graphene.agent":"db-1","graphene.entity":"docker/run-2-db-1-postgres"},"values":[[1700000000,"1"]]}
	]}}`)

	frames, err := metricFrames(raw, "run-1")

	require.NoError(t, err)
	require.Equal(t, map[string]string{"machine": "db-1"}, frames[0].Fields[1].Labels)
}

// The pipeline names an agent <run>-<machine>; a reader knows the machine.
func TestMetricFramesNameTheMachineWithoutTheRun(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"status":"success","data":{"result":[
		{"metric":{"graphene.agent":"run-1-db-2","graphene.entity":"docker/run-1-db-2-postgres"},"values":[[1700000000,"1"]]}
	]}}`)

	frames, err := metricFrames(raw, "run-1")

	require.NoError(t, err)
	require.Equal(t, map[string]string{"machine": "db-2", "container": "db-2-postgres"}, frames[0].Fields[1].Labels)
}

func TestMetricFramesRefuseAFailedQuery(t *testing.T) {
	t.Parallel()

	_, err := metricFrames(json.RawMessage(`{"status":"error","error":"bad selector"}`), "run-1")
	require.ErrorContains(t, err, "bad selector")
}
