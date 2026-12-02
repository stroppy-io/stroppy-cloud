//go:build integration

package application

import (
	"os"
	"strconv"
	"time"
)

// testDeadlockTimeout is the Temporal test environment's deadlock
// detector timeout: the race build's default, or the value the
// STROPPY_TEST_DEADLOCK_TIMEOUT_MS variable sets (0 = the SDK default).
func testDeadlockTimeout() time.Duration {
	if raw := os.Getenv("STROPPY_TEST_DEADLOCK_TIMEOUT_MS"); raw != "" {
		millis, err := strconv.Atoi(raw)
		if err == nil && millis >= 0 {
			return time.Duration(millis) * time.Millisecond
		}
	}

	return raceDeadlockTimeout
}
