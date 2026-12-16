package spec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func icelake(name, role string, ramGB float64) MachineReport {
	return MachineReport{
		Role: role, Name: name, Size: "l", Platform: "standard-v3", DiskClasses: []string{"ssd"},
		Facts: &MachineFacts{
			Model: "Intel Xeon Processor (Icelake)", Vendor: "GenuineIntel", Sockets: 1, CoresPerSocket: 4,
			ThreadsPerCore: 2, NUMANodes: 1, VCPU: 8, RAMGB: ramGB,
		},
	}
}

func TestHardwareKey(t *testing.T) {
	t.Parallel()

	loaded := func(role string) bool { return role == "db" }

	for _, tc := range []struct {
		name     string
		machines []MachineReport
		want     string
	}{
		{
			name: "the same machines read the same, whatever the kernel kept of the memory they were ordered with",
			machines: []MachineReport{
				icelake("db-1", "db", 31.342578887939453),
				icelake("db-2", "db", 31.342575073242188),
			},
			want: "2xIntel Xeon Processor (Icelake)|GenuineIntel|1/4/2|1|8c32g|ssd:standard-v3",
		},
		{
			name:     "a role the test does not load is left out",
			machines: []MachineReport{icelake("db-1", "db", 31.34), icelake("runner-1", "runner", 15.6)},
			want:     "1xIntel Xeon Processor (Icelake)|GenuineIntel|1/4/2|1|8c32g|ssd:standard-v3",
		},
		{
			name:     "a machine without facts reads by its ordered size",
			machines: []MachineReport{{Role: "db", Size: "m", VCPU: 4, RAMGB: 16, Platform: "standard-v3"}},
			want:     "1xm|4c16g|:standard-v3",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, HardwareKey(tc.machines, loaded))
		})
	}
}

func TestHardwareKeyOrdersEqualGroupsByIdentity(t *testing.T) {
	t.Parallel()

	runner := icelake("db-2", "db", 15.6)
	runner.Facts.VCPU = 4
	one := []MachineReport{icelake("db-1", "db", 31.3), runner}
	other := []MachineReport{runner, icelake("db-1", "db", 31.3)}
	for range 20 {
		require.Equal(t, HardwareKey(one, nil), HardwareKey(other, nil))
	}
}

func TestHardwareGroups(t *testing.T) {
	t.Parallel()

	small := icelake("db-3", "db", 15.6)
	small.Facts.VCPU = 4
	got := HardwareGroups([]MachineReport{
		icelake("db-1", "db", 31.342578887939453), small, icelake("db-2", "db", 31.342575073242188),
		icelake("runner-1", "runner", 31.3),
	}, func(role string) bool { return role == "db" })
	require.Equal(t, []HardwareGroup{
		{Count: 2, Model: "Intel Xeon Processor (Icelake)", VCPU: 8, RAMGB: 32, Platform: "standard-v3", Disks: []string{"ssd"}},
		{Count: 1, Model: "Intel Xeon Processor (Icelake)", VCPU: 4, RAMGB: 16, Platform: "standard-v3", Disks: []string{"ssd"}},
	}, got)
}

func BenchmarkHardwareKey(b *testing.B) {
	machines := []MachineReport{icelake("db-1", "db", 31.34), icelake("db-2", "db", 31.34), icelake("db-3", "db", 15.6)}
	for b.Loop() {
		HardwareKey(machines, nil)
	}
}
