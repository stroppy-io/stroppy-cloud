//go:build linux

package exec

import (
	"fmt"
	"runtime/debug"

	"golang.org/x/sys/unix"
)

// setMemoryLimit bounds the worker's memory the kernel enforces: RLIMIT_DATA
// (the heap: brk and private anonymous mappings, which is where a Go
// process keeps its allocations) at megabytes MB. The collector's own
// limit is set just under it, so it works hard before the kernel refuses.
//
// Measured: the runtime reserves about 1.2 GB of address space at start
// (1.9 GB under -race), independent of GOMAXPROCS, which made RLIMIT_AS
// unusable (a 2 GB bound killed some workers at start and let others run);
// the data segment at start is 44 MB (310 MB under -race), and a process
// allocating past RLIMIT_DATA dies with the runtime's out-of-memory abort.
func setMemoryLimit(megabytes int) error {
	if megabytes <= 0 {
		return fmt.Errorf("pack worker: memory limit %d MB: %w", megabytes, errMemoryRequired)
	}

	limit := uint64(megabytes) << bitsPerMB
	if err := unix.Setrlimit(unix.RLIMIT_DATA, &unix.Rlimit{Cur: limit, Max: limit}); err != nil {
		return fmt.Errorf("pack worker: memory limit %d MB: %w", megabytes, err)
	}

	debug.SetMemoryLimit(int64(megabytes) << bitsPerMB)

	return nil
}
