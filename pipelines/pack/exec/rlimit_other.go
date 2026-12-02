//go:build !linux

package exec

import "fmt"

// setMemoryLimit is unsupported off Linux: the pool is a Linux facility.
func setMemoryLimit(mb int) error {
	if mb <= 0 {
		return nil
	}
	return fmt.Errorf("pack worker: the memory limit is supported on linux only")
}
