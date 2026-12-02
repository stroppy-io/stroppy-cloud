//go:build integration && race

package application

import "time"

// raceDeadlockTimeout: under the race detector a workflow goroutine runs
// several times slower and Temporal's 1 s deadlock detector fires on
// healthy code (TMPRL1101); the test environment waits longer instead.
// Production workers never see this value.
const raceDeadlockTimeout = 10 * time.Minute
