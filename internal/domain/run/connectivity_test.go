package run

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/workflows"
)

func networkChecked(id int64, payload string) RawEvent {
	return RawEvent{ID: id, At: time.Unix(id, 0).UTC(), Kind: "note", Subject: "network.checked", Input: json.RawMessage(payload)}
}

func TestProjectionConnectivity(t *testing.T) {
	st := NewState()
	o := st.Apply(StatusRunning, networkChecked(7, `{"stage":"deploy","total":2,"failed":1,"critical":1,
		"pairs":[
			{"from":"runner-1","to":"db-1","port":5432,"address":"10.0.0.5:5432","container":"postgres","critical":true,"outcome":"timeout","latency_ms":3000,"attempts":4,"error":"i/o timeout"},
			{"from":"runner-1","to":"db-1","port":9187,"critical":false,"outcome":"ok","latency_ms":0.4,"attempts":1}
		],
		"snapshots":[{"machine":"db-1","artifact":"artifact/8f1c3f2a-netdiag-probe-db-1"}]}`))
	c := st.Connectivity
	if c == nil || c.Total != 2 || c.Failed != 1 || c.Critical != 1 || len(c.Pairs) != 2 || len(c.Snapshots) != 1 {
		t.Fatalf("state %+v", c)
	}
	if !c.CheckedAt.Equal(time.Unix(7, 0)) || c.Pairs[0].Outcome != "timeout" || c.Pairs[0].Container != "postgres" {
		t.Fatalf("pair %+v", c.Pairs[0])
	}
	ev := o.Timeline
	if ev == nil || ev.Kind != "network.checked" || !strings.Contains(ev.Error, "db-1:5432 from runner-1 (timeout)") {
		t.Fatalf("timeline %+v", ev)
	}
	if pairs := ev.Payload["pairs"].([]any); len(pairs) != 1 {
		t.Fatalf("the timeline keeps the failed paths only: %v", pairs)
	}

	// A later report replaces the earlier one; an unknown outcome reads as other.
	st.Apply(StatusRunning, networkChecked(9, `{"stage":"workload","total":1,"failed":1,"critical":1,"pairs":[{"from":"runner-1","to":"db-1","port":5432,"critical":true,"outcome":"filtered"}]}`))
	if c := st.Connectivity; c.Stage != "workload" || len(c.Pairs) != 1 || c.Pairs[0].Outcome != "other" || c.Snapshots == nil {
		t.Fatalf("replaced %+v", c)
	}
}

func TestArtifactRefsIncludeNetworkSnapshots(t *testing.T) {
	r := Run{Result: json.RawMessage(`{"artifacts":["artifact/a-log","artifact/a-netdiag-probe-db-1"]}`)}
	r.State.Connectivity = &ConnectivityState{Snapshots: []ConnectivitySnapshot{
		{Machine: "db-1", Artifact: "artifact/a-netdiag-probe-db-1"},
		{Machine: "runner-1", Artifact: "artifact/a-netdiag-probe-runner-1"},
	}}
	got := artifactRefs(&r)
	if strings.Join(got, ",") != "artifact/a-log,artifact/a-netdiag-probe-db-1,artifact/a-netdiag-probe-runner-1" {
		t.Fatalf("refs %v", got)
	}
	// A run without a result still serves its snapshots.
	r.Result = nil
	if refs := artifactRefs(&r); len(refs) != 2 {
		t.Fatalf("refs %v", refs)
	}
}

// A package run's result names its saved files without the kind prefix; the
// handlers ask Graphene for them by their full ref, once each.
func TestArtifactRefsIncludePackageFiles(t *testing.T) {
	t.Parallel()

	r := Run{Result: json.RawMessage(`{"test":"x","files":[{"key":"report","name":"file-report","sha256":"abc","size":21},{"key":"config","name":"file-config","sha256":"def","size":4}]}`)}
	refs := artifactRefs(&r)
	if strings.Join(refs, ",") != "artifact/file-report,artifact/file-config" {
		t.Fatalf("refs %v", refs)
	}
	// A legacy result keeps its own list; a connectivity snapshot joins once.
	r.Result = json.RawMessage(`{"artifacts":["artifact/a-log"],"files":[{"key":"report","name":"file-report","sha256":"abc","size":21}]}`)
	r.State.Connectivity = &ConnectivityState{Snapshots: []ConnectivitySnapshot{{Machine: "db-1", Artifact: "artifact/file-report"}}}
	if got := artifactRefs(&r); strings.Join(got, ",") != "artifact/a-log,artifact/file-report" {
		t.Fatalf("refs %v", got)
	}
}

// The pipeline's connectivity milestone is read through its public door: a
// path it reports names the machine that dialed and the machine dialed,
// and the timeline words it so.
func TestConnectivityReadsThePipelinesPath(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(map[string]any{
		"stage": "deploy", "total": 1, "failed": 1, "critical": 1,
		"pairs": []workflows.NetPath{{
			From: "runner-1", To: "db-1", Port: 5432, Address: "10.0.0.5", Critical: true,
			Outcome: "refused", LatencyMs: 0.2, Attempts: 60, Error: "dial tcp: connection refused",
		}},
	})
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))

	state, err := connectivityOf(payload, time.Unix(7, 0))
	require.NoError(t, err)
	require.Equal(t, "db-1:5432 from runner-1 (refused)", state.reason())
	require.Equal(t, "dial tcp: connection refused", state.Pairs[0].Error)
}
