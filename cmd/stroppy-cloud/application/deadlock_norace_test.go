//go:build integration && !race

package application

import "time"

// raceDeadlockTimeout is the SDK's own default outside the race build.
const raceDeadlockTimeout time.Duration = 0
