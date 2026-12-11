package activities

import (
	"encoding/json"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// PayloadSize is how large a value is as the engine carries it between a
// workflow and an activity: JSON, bytes as base64.
func PayloadSize(value any) int {
	raw, err := json.Marshal(value)
	if err != nil {
		return int(^uint(0) >> 1)
	}

	return len(raw)
}

// PayloadFits says whether the engine carries a value that is about to
// cross between a workflow and an activity. Past spec.MaxPayloadBytes
// Temporal refuses the payload itself: the call cannot even report its
// failure and is retried without end. What may grow with a run's data (a
// file read, written or saved) is asked before it travels, so the run fails
// by name instead.
func PayloadFits(value any) bool {
	return PayloadSize(value) <= spec.MaxPayloadBytes
}
