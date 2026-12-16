package spec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The default ladder is design §10.1: a class doubles at every step, its
// index is 100 per vCPU; the memory profiles are 2, 4 and 8 GB per vCPU.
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
	require.Equal(t, []Memory{{"highcpu", 2}, {"standard", 4}, {"highmem", 8}}, lineup.Memories)

	cases := map[string]struct {
		size, mem string
		vcpu      int
		ram       float64
	}{
		"xs standard":  {"xs", "standard", 2, 8},
		"m highcpu":    {"m", "highcpu", 8, 16},
		"m highmem":    {"m", "highmem", 8, 64},
		"3xl standard": {"3xl", "standard", 128, 512},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			vcpu, ram, err := lineup.Shape(c.size, c.mem)
			require.NoError(t, err)
			require.Equal(t, c.vcpu, vcpu)
			require.InDelta(t, c.ram, ram, 1e-9)
		})
	}

	_, _, err := lineup.Shape("huge", "standard")
	require.ErrorIs(t, err, ErrLineup)
	_, _, err = lineup.Shape("m", "tiny")
	require.ErrorIs(t, err, ErrLineup)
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
// no numbers for a class the language does not have.
func TestLineupValidate(t *testing.T) {
	t.Parallel()

	sizes, mems := []string{"xs", "s", "m", "l", "xl", "xxl", "3xl"}, []string{"highcpu", "standard", "highmem"}
	require.NoError(t, DefaultLineup().Validate(sizes, mems))

	empty := Lineup{}
	require.ErrorIs(t, empty.Validate(sizes, mems), ErrLineup)

	zero := DefaultLineup()
	zero.Classes[0].VCPU = 0
	require.ErrorIs(t, zero.Validate(sizes, mems), ErrLineup)

	extra := DefaultLineup()
	extra.Classes = append(extra.Classes, Class{"4xl", 256, 25600})
	require.ErrorIs(t, extra.Validate(sizes, mems), ErrLineup)

	short := DefaultLineup()
	short.Classes = short.Classes[1:]
	require.ErrorIs(t, short.Validate(sizes, mems), ErrLineup)
}
