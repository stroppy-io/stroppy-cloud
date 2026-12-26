package settings

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
)

func TestQueuePatch_Check(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		limits []AtOnce
		reason string
	}{
		"nothing named":           {},
		"two systems":             {limits: []AtOnce{{System: "YDB", Runs: 1}, {System: "PostgreSQL", Runs: 2}}},
		"one system twice":        {limits: []AtOnce{{System: "YDB", Runs: 1}, {System: " ydb", Runs: 2}}, reason: "queue_system_twice"},
		"a system without a name": {limits: []AtOnce{{System: "  ", Runs: 1}}, reason: "queue_system_empty"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := (&QueuePatch{AtOnce: tc.limits}).check()
			if tc.reason == "" {
				require.NoError(t, err)

				return
			}

			var refusal *errs.Error
			require.ErrorAs(t, err, &refusal)
			require.Equal(t, tc.reason, refusal.Reason)
		})
	}
}
