package settings

import (
	"strings"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
)

// PauseReason is why the queue is paused; empty when it is not.
type PauseReason string

// Pause reasons.
const (
	NotPaused PauseReason = ""
	// PausedByUser: somebody paused the queue.
	PausedByUser PauseReason = "user"
	// PausedByFailures: runs failed in a row, StopAfterFailures of them.
	PausedByFailures PauseReason = "failures"
)

// PauseReasons lists every reason (the contract's enum mirrors it).
func PauseReasons() []PauseReason { return []PauseReason{PausedByUser, PausedByFailures} }

// Queue is what holds the run queue besides the provider's quotas. The zero
// value holds nothing.
type Queue struct {
	Pause PauseReason
	// SpareMachines of the provider's instance quota stay free.
	SpareMachines int
	// CreatingAtOnce is how many machines are created at the same time;
	// 0 = any number.
	CreatingAtOnce int
	// StopAfterFailures pauses the queue once this many runs in a row,
	// ended after CountsFrom, have failed; 0 = never.
	StopAfterFailures int
	CountsFrom        time.Time
	AtOnce            []AtOnce
}

// AtOnce is how many runs of a system under test go at the same time.
type AtOnce struct {
	System string `json:"system"`
	Runs   int    `json:"runs"`
}

// QueuePatch is a partial update; nil = keep.
type QueuePatch struct {
	Paused            *bool
	SpareMachines     *int
	CreatingAtOnce    *int
	StopAfterFailures *int
	AtOnce            []AtOnce
}

// check refuses a system named twice: which limit holds would be a guess.
func (p *QueuePatch) check() error {
	seen := make(map[string]bool, len(p.AtOnce))

	for i := range p.AtOnce {
		limit := &p.AtOnce[i]
		limit.System = strings.TrimSpace(limit.System)
		key := strings.ToLower(limit.System)

		if key == "" {
			return errs.Invalid("queue.at_once: a system has no name").Because("queue_system_empty")
		}

		if seen[key] {
			return errs.Invalid("queue.at_once: "+limit.System+" is named twice").
				Because("queue_system_twice", "system", limit.System)
		}

		seen[key] = true
	}

	return nil
}
