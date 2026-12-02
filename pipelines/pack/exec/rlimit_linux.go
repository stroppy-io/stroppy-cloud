//go:build linux

package exec

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// setMemoryLimit caps the process's address space (RLIMIT_AS) at mb MB.
func setMemoryLimit(mb int) error {
	if mb <= 0 {
		return nil
	}
	limit := uint64(mb) << 20
	if err := unix.Setrlimit(unix.RLIMIT_AS, &unix.Rlimit{Cur: limit, Max: limit}); err != nil {
		return fmt.Errorf("pack worker: memory limit %d MB: %w", mb, err)
	}
	return nil
}
