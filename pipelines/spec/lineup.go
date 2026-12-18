package spec

import (
	"errors"
	"fmt"
	"math"
)

// ErrLineup is a lineup calibration cannot name classes from.
var ErrLineup = errors.New("lineup: classes are required")

// Lineup is the ladder of classes calibration names a measured machine by
// (design §10.1): a machine's class is the step nearest its measured index.
// A class orders nothing: the launch orders a machine by its vCPU and RAM.
// The server's configuration is its source, and a run carries it.
type Lineup struct {
	Classes []Class `json:"classes,omitempty"`
}

// Class is a step of the ladder: its key, its vCPU and its index — what a
// machine of the step is expected to reach.
type Class struct {
	Key   string `json:"key"`
	VCPU  int    `json:"vcpu"`
	Index int    `json:"index"`
}

// The ladder of design §10.1: a class doubles at every step, its index is
// 100 per vCPU.
func DefaultLineup() Lineup {
	lineup := Lineup{Classes: make([]Class, 0, ladderClasses)}

	for i, key := range []string{"xs", "s", "m", "l", "xl", "xxl", "3xl"} {
		vcpu := 1 << (i + 1)
		lineup.Classes = append(lineup.Classes, Class{Key: key, VCPU: vcpu, Index: indexPerVCPU * vcpu})
	}

	return lineup
}

// The ladder's constants: seven classes; its unit is a vCPU of the reference
// platform.
const (
	ladderClasses = 7
	indexPerVCPU  = 100
)

// NearestClass is the ladder step nearest to a machine of this index on the
// ladder's own scale: steps double, so the distance is the ratio, and the
// border between two steps is their geometric mean. Equal machines measured
// a few percent apart (prod: p10 to p90 within ±7 %) stay on one step,
// where "the greatest step reached" split them at the step's index. No
// index (zero or below) reads as the first step.
func (l Lineup) NearestClass(index int) string {
	nearest, distance := "", math.Inf(1)

	for _, class := range l.Classes {
		if class.Index <= 0 {
			continue
		}

		gap := math.Inf(1)
		if index > 0 {
			gap = math.Abs(math.Log(float64(index) / float64(class.Index)))
		}

		if nearest == "" || gap < distance {
			nearest, distance = class.Key, gap
		}
	}

	return nearest
}

// Validate refuses a lineup calibration cannot name classes from: none, a
// class without its numbers, or two of one key.
func (l Lineup) Validate() error {
	if len(l.Classes) == 0 {
		return ErrLineup
	}

	seen := make(map[string]bool, len(l.Classes))

	for _, class := range l.Classes {
		if class.Key == "" || class.VCPU <= 0 || class.Index <= 0 || seen[class.Key] {
			return fmt.Errorf("%w: class %q: a unique key, positive vcpu and index", ErrLineup, class.Key)
		}

		seen[class.Key] = true
	}

	return nil
}
