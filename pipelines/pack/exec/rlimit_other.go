//go:build !linux

package exec

import "runtime/debug"

// setMemoryLimit has no kernel bound off Linux (RLIMIT_DATA is Linux's);
// the collector's limit is all a developer's machine gets. Production
// runs the worker on Linux, where the kernel enforces the bound.
func setMemoryLimit(megabytes int) error {
	debug.SetMemoryLimit(int64(megabytes) << bitsPerMB)

	return nil
}
