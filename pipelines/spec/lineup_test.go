package spec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The default ladder is design §10.1: a class doubles at every step, its
// index is 100 per vCPU. It names measured machines; it orders none.
func TestDefaultLineup(t *testing.T) {
	t.Parallel()

	lineup := DefaultLineup()
	require.Equal(t, []Class{
		{"xs", 2, 200},
		{"s", 4, 400},
		{"m", 8, 800},
		{"l", 16, 1600},
		{"xl", 32, 3200},
		{"xxl", 64, 6400},
		{"3xl", 128, 12800},
	}, lineup.Classes)
	require.NoError(t, lineup.Validate())
	require.ErrorIs(t, Lineup{}.Validate(), ErrLineup)
	require.ErrorIs(t, Lineup{Classes: []Class{{"m", 8, 800}, {"m", 16, 1600}}}.Validate(), ErrLineup)
	require.ErrorIs(t, Lineup{Classes: []Class{{"m", 0, 800}}}.Validate(), ErrLineup)
}

// A machine's index places it on the nearest ladder step on the step's own
// scale (each step doubles): equal machines measured a few percent apart
// stay on one step, the border between two steps is their geometric mean.
func TestNearestClass(t *testing.T) {
	t.Parallel()

	lineup := DefaultLineup()
	for index, want := range map[int]string{
		0: "xs", 1: "xs", 200: "xs", 282: "xs", 283: "s", 400: "s",
		// The reference machine of 8 vCPU (m) measured at prod's p10 and p90.
		784: "m", 800: "m", 872: "m", 1131: "m", 1132: "l",
		3199: "xl", 12800: "3xl", 99999: "3xl",
	} {
		require.Equal(t, want, lineup.NearestClass(index), "index %d", index)
	}
}

// The reference platform measured on prod (standard-v3, version 1): with
// the busy-vCPU score as the reference, its 8-vCPU machines sit on m.
func TestReferenceMachineIndexesItsSize(t *testing.T) {
	t.Parallel()

	for _, cpuMT := range []float64{9238.7, 9421.9, 10265.3} { // 8 vCPU at p10, median, p90
		calib := Calib{CPUMT: cpuMT}.WithIndex(DefaultLineup(), 1178)
		require.Equal(t, "m", calib.EffectiveClass, "cpu_mt %v, index %d", cpuMT, calib.Index)
	}
}

// The lineup names the vocabulary exactly: no class without its numbers,
