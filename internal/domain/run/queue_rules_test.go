package run

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	pipelinespec "github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// queuedRun is a queued run of a system on so many machines.
func queuedRun(profile uuid.UUID, system string, machines int) Run {
	input := map[string]any{"provider": pipelinespec.Provider{Kind: pipelinespec.ProviderAWS}}
	r := Run{ID: uuid.New(), Status: StatusPending, RunSpec: mustJSON(input)}
	r.Snapshot.ProviderProfile.ID = profile
	r.Snapshot.Pack = &PackSnapshot{
		Machines: make([]pipelinespec.Machine, machines),
		Topology: &bind.Plan{System: []decl.SystemPart{{Name: system}}},
	}

	return r
}

// startingOn is one admitted run whose machines are still being created.
func startingOn(profile uuid.UUID, machines int) []Starting {
	input := map[string]any{
		"provider": pipelinespec.Provider{Kind: pipelinespec.ProviderAWS}, "machines": make([]pipelinespec.Machine, machines),
	}

	return []Starting{{ID: uuid.New(), ProfileID: profile, Spec: mustJSON(input)}}
}

func TestQueueRules_Decide(t *testing.T) {
	t.Parallel()

	profile := uuid.New()
	ydb := func(machines int) Run { return queuedRun(profile, "YDB", machines) }
	postgres := func(machines int) Run { return queuedRun(profile, "PostgreSQL", machines) }
	one := []settings.AtOnce{{System: "ydb", Runs: 1}}

	for name, tc := range map[string]struct {
		rules    settings.Queue
		going    [][]string
		starting []Starting
		runs     []Run
		waits    []WaitReason
	}{
		"no rules": {runs: []Run{ydb(4), ydb(4)}, waits: []WaitReason{"", ""}},
		"paused by a user": {
			rules: settings.Queue{Pause: settings.PausedByUser}, runs: []Run{postgres(1)}, waits: []WaitReason{WaitPaused},
		},
		"paused by failures": {
			rules: settings.Queue{Pause: settings.PausedByFailures}, runs: []Run{postgres(1)}, waits: []WaitReason{WaitFailures},
		},
		"one of a system goes, the ones behind it wait": {
			rules: settings.Queue{AtOnce: one}, runs: []Run{ydb(1), ydb(1), postgres(1)}, waits: []WaitReason{"", WaitAtOnce, ""},
		},
		"a started run takes the place": {
			rules: settings.Queue{AtOnce: one}, going: [][]string{{"YDB", "HAProxy"}}, runs: []Run{ydb(1), postgres(1)},
			waits: []WaitReason{WaitAtOnce, ""},
		},
		"spare machines stay free": {
			rules: settings.Queue{SpareMachines: 5}, runs: []Run{postgres(6), postgres(4)}, waits: []WaitReason{WaitSpareMachines, ""},
		},
		"machines are created so many at once": {
			rules: settings.Queue{CreatingAtOnce: 5}, runs: []Run{postgres(3), postgres(2), postgres(1)},
			waits: []WaitReason{"", "", WaitCreating},
		},
		"nobody overtakes a stand that waits to be created": {
			rules: settings.Queue{CreatingAtOnce: 5}, runs: []Run{postgres(3), postgres(4), postgres(1), postgres(0)},
			waits: []WaitReason{"", WaitCreating, WaitCreating, ""},
		},
		"a stand over the limit is created alone": {
			rules: settings.Queue{CreatingAtOnce: 5}, runs: []Run{postgres(7), postgres(1)}, waits: []WaitReason{"", WaitCreating},
		},
		"the machines of a started run count until its stand is up": {
			rules: settings.Queue{CreatingAtOnce: 5}, starting: startingOn(profile, 4), runs: []Run{postgres(2)},
			waits: []WaitReason{WaitCreating},
		},
		"the quota itself is named first": {
			rules: settings.Queue{SpareMachines: 5}, runs: []Run{postgres(11)}, waits: []WaitReason{WaitQuota},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			svc := &Service{access: queueAccess{}, repo: queueRepo{going: tc.going, starting: tc.starting}, pack: &PackAdmission{}}
			quotas := map[uuid.UUID]quotaRead{profile: {
				profile: provider.Profile{Kind: provider.KindAWS, Status: provider.StatusReady, ConfigRevision: provider.ConfigRevision},
				quotas:  []provider.Quota{{Name: instanceQuota, Limit: 128, Used: 118}},
			}}
			got, err := svc.decideWithImage(t.Context(), uuid.New(), tc.runs, quotas, "image", &tc.rules)
			require.NoError(t, err)

			for i, want := range tc.waits {
				require.Equal(t, want, got.waits[i].WaitingFor, "run %d", i)
				require.Equal(t, want == "", got.admit[i], "run %d", i)
			}
		})
	}
}

type fixedRules struct {
	settings.Queue
	paused *int
}

func (r fixedRules) QueueRules(context.Context, uuid.UUID) (settings.Queue, error) {
	return r.Queue, nil
}

func (r fixedRules) PauseQueue(context.Context, uuid.UUID) error { *r.paused++; return nil }

func TestReadRules_PausesAfterFailuresInARow(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		rules  settings.Queue
		failed int
		pause  settings.PauseReason
		saved  int
	}{
		"never":                  {failed: 9},
		"one of them passed":     {rules: settings.Queue{StopAfterFailures: 4}, failed: 3},
		"all of them failed":     {rules: settings.Queue{StopAfterFailures: 4}, failed: 4, pause: settings.PausedByFailures, saved: 1},
		"a user paused it first": {rules: settings.Queue{StopAfterFailures: 4, Pause: settings.PausedByUser}, failed: 4, pause: settings.PausedByUser},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			saved := 0
			svc := &Service{repo: queueRepo{failed: tc.failed}, rules: fixedRules{Queue: tc.rules, paused: &saved}}
			got, err := svc.readRules(t.Context(), uuid.New())
			require.NoError(t, err)
			require.Equal(t, tc.pause, got.Pause)
			require.Equal(t, tc.saved, saved)
		})
	}
}
