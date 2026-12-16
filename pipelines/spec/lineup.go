package spec

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// ErrLineup is a lineup the interpreter cannot order machines from.
var ErrLineup = errors.New("lineup: classes and memories are required")

// Lineup is the nominal ladder (design §10.1): what a role's size and
// memory profile mean in vCPU, RAM and index. One for every role; the
// server's configuration is its source, and a run carries it.
type Lineup struct {
	Classes  []Class  `json:"classes,omitempty"`
	Memories []Memory `json:"memories,omitempty"`
}

// Class is a nominal class: its vCPU and its index — the ladder step a
// machine of this class is expected to reach (design §10.1).
type Class struct {
	Key   string `json:"key"`
	VCPU  int    `json:"vcpu"`
	Index int    `json:"index"`
}

// Memory is a memory profile: GB of RAM per vCPU.
type Memory struct {
	Key      string  `json:"key"`
	GBPerCPU float64 `json:"gb_per_cpu"`
}

// The ladder of design §10.1: a class doubles at every step, its index is
// 100 per vCPU.
func DefaultLineup() Lineup {
	lineup := Lineup{
		Classes:  make([]Class, 0, ladderClasses),
		Memories: []Memory{{"highcpu", 2}, {"standard", 4}, {"highmem", 8}},
	}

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

// Shape is a role's machine: vCPU and RAM for its nominal class and memory
// profile.
func (l Lineup) Shape(size, mem string) (int, float64, error) {
	class, found := l.class(size)
	if !found {
		return 0, 0, fmt.Errorf("%w: class %q", ErrLineup, size)
	}

	profile, found := l.memory(mem)
	if !found {
		return 0, 0, fmt.Errorf("%w: memory profile %q", ErrLineup, mem)
	}

	return class.VCPU, float64(class.VCPU) * profile.GBPerCPU, nil
}

// IndexOf is a class's ladder index.
func (l Lineup) IndexOf(size string) (int, bool) {
	class, found := l.class(size)

	return class.Index, found
}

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

// Validate refuses a lineup that cannot order machines: every class and
// memory of the vocabulary must have its numbers, and nothing else.
func (l Lineup) Validate(classes, memories []string) error {
	if len(l.Classes) == 0 || len(l.Memories) == 0 {
		return ErrLineup
	}

	var haveClasses, haveMemories []string

	for _, class := range l.Classes {
		if class.VCPU <= 0 || class.Index <= 0 {
			return fmt.Errorf("%w: class %q: vcpu and index must be positive", ErrLineup, class.Key)
		}

		haveClasses = append(haveClasses, class.Key)
	}

	for _, memory := range l.Memories {
		if memory.GBPerCPU <= 0 {
			return fmt.Errorf("%w: memory %q: gb_per_cpu must be positive", ErrLineup, memory.Key)
		}

		haveMemories = append(haveMemories, memory.Key)
	}

	slices.Sort(haveClasses)
	slices.Sort(classes)
	slices.Sort(haveMemories)
	slices.Sort(memories)

	if !slices.Equal(haveClasses, classes) || !slices.Equal(haveMemories, memories) {
		return fmt.Errorf("%w: the classes and memories must be exactly the vocabulary's", ErrLineup)
	}

	return nil
}

func (l Lineup) class(key string) (Class, bool) {
	for _, class := range l.Classes {
		if class.Key == key {
			return class, true
		}
	}

	return Class{}, false
}

func (l Lineup) memory(key string) (Memory, bool) {
	for _, memory := range l.Memories {
		if memory.Key == key {
			return memory, true
		}
	}

	return Memory{}, false
}
