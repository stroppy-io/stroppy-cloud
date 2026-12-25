// Package archive keeps the telemetry of the runs people come back to. The
// shared stores drop metrics, logs and traces by age and size and know
// nothing of runs, while a place in the public rating and a share link
// outlive them. A finished run of the public rating, or one with a working
// share link, is copied into a store without expiry and leaves it only when
// the run itself is deleted.
//
// The archive never makes room for itself: a store that is almost full takes
// no new runs until someone enlarges it.
package archive

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Signal is one kind of telemetry, kept in a store of its own.
type Signal string

// The signals, a vocabulary of the contract (ArchiveSignal).
const (
	SignalMetrics Signal = "metrics"
	SignalLogs    Signal = "logs"
	SignalTraces  Signal = "traces"
)

// Signals lists the vocabulary in contract order.
func Signals() []Signal { return []Signal{SignalMetrics, SignalLogs, SignalTraces} }

// Level is how full the archive is.
type Level string

// The levels, a vocabulary of the contract (ArchiveLevel).
const (
	// LevelOK: there is room.
	LevelOK Level = "ok"
	// LevelWarning: a store is past its warning share.
	LevelWarning Level = "warning"
	// LevelFull: a store is past its stop share, new runs are not copied.
	LevelFull Level = "full"
)

// Levels lists the vocabulary in contract order.
func Levels() []Level { return []Level{LevelOK, LevelWarning, LevelFull} }

const (
	// settle is how long after a run's end its last telemetry may still be
	// on the way to the shared stores.
	settle = 10 * time.Minute
	// margin widens the copied window past the run on both sides: the
	// clocks of the machines are not the server's.
	margin = 5 * time.Minute
	// retryFirst and retryMax bound the pause after a failed copy, doubled
	// with every attempt.
	retryFirst = 5 * time.Minute
	retryMax   = 6 * time.Hour
)

// Run is one run as the archive addresses it.
type Run struct {
	ID        uuid.UUID
	Namespace string
	// Graphene is the run's id in the telemetry's labels.
	Graphene string
	// Start and End bound the telemetry to copy.
	Start, End time.Time
	// Attempts is how many copies were begun before.
	Attempts int
}

// Copied is what a copy left out.
type Copied struct {
	// SpansDropped counts the spans past the bound of one run. Metrics and
	// logs are never cut.
	SpansDropped int64
}

// Counts is how many runs the archive holds and how many wait.
type Counts struct {
	Archived int
	Waiting  int
	// Failed is how many of the waiting ones failed at least once.
	Failed int
}

// Fill is how much of its share one store uses.
type Fill struct {
	Signal Signal
	Used   int64
	Limit  int64
}

// Store is one store on the status page.
type Store struct {
	Fill

	Level Level
}

// Status is the archive as the platform administrators see it. Level is the
// worst of its stores.
type Status struct {
	Level  Level
	Counts Counts
	Stores []Store
}

// Repository keeps which runs are archived.
type Repository interface {
	// Pending are the runs to copy: finished before settled, of the public
	// rating or with a link that works at now, not deleted, not archived,
	// and not pausing after a failure; oldest first.
	Pending(ctx context.Context, settled, now time.Time, limit int) ([]Run, error)
	// Begin notes that a copy started, so an interrupted one is known.
	Begin(ctx context.Context, runID uuid.UUID) error
	Done(ctx context.Context, runID uuid.UUID, at time.Time, copied Copied) error
	Failed(ctx context.Context, runID uuid.UUID, retryAt time.Time, cause string) error
	// Deleted are the deleted runs the archive still holds anything of.
	Deleted(ctx context.Context, limit int) ([]Run, error)
	Forget(ctx context.Context, runID uuid.UUID) error
	Counts(ctx context.Context, settled, now time.Time) (Counts, error)
}

// Stores is the archive's own storage and the way into it.
type Stores interface {
	Copy(ctx context.Context, run *Run) (Copied, error)
	// Remove takes everything of a run out and answers when it is gone.
	Remove(ctx context.Context, run *Run) error
	Fill(ctx context.Context) ([]Fill, error)
}

// Limits are the shares of a store at which the archive warns and stops.
type Limits struct {
	WarnPercent int
	StopPercent int
}

// ErrFull is an archive that takes no new runs.
var ErrFull = errors.New("the telemetry archive is full")

// Service copies and removes.
type Service struct {
	repo   Repository
	stores Stores
	limits Limits
	now    func() time.Time
}

// New builds the service.
func New(repo Repository, stores Stores, limits Limits, now func() time.Time) *Service {
	return &Service{repo: repo, stores: stores, limits: limits, now: now}
}

// batch is how many runs one pass takes; the next pass takes the rest.
const batch = 20

// Pass removes what deleted runs left and copies what waits, one run at a
// time: the shared stores serve the runs in flight first. The errors of
// single runs are joined, one does not hold up the others.
func (s *Service) Pass(ctx context.Context) error {
	removal := s.removeDeleted(ctx)

	now := s.now()

	waiting, err := s.repo.Pending(ctx, now.Add(-settle), now, batch)
	if err != nil {
		return errors.Join(removal, fmt.Errorf("archive: runs to copy: %w", err))
	}

	failures := []error{removal}

	for i := range waiting {
		// Asked before each copy: the previous one may have filled a store.
		fill, err := s.stores.Fill(ctx)
		if err != nil {
			return errors.Join(append(failures, fmt.Errorf("archive: fill: %w", err))...)
		}

		if s.level(fill) == LevelFull {
			return errors.Join(append(failures, ErrFull)...)
		}

		failures = append(failures, s.keep(ctx, &waiting[i]))

		if ctx.Err() != nil {
			break
		}
	}

	return errors.Join(failures...)
}

func (s *Service) removeDeleted(ctx context.Context) error {
	gone, err := s.repo.Deleted(ctx, batch)
	if err != nil {
		return fmt.Errorf("archive: deleted runs: %w", err)
	}

	failures := make([]error, 0, len(gone))

	for i := range gone {
		run := widened(&gone[i])
		if err := s.stores.Remove(ctx, &run); err != nil {
			failures = append(failures, fmt.Errorf("archive: remove run %s: %w", run.ID, err))

			continue
		}

		if err := s.repo.Forget(ctx, run.ID); err != nil {
			failures = append(failures, fmt.Errorf("archive: forget run %s: %w", run.ID, err))
		}
	}

	return errors.Join(failures...)
}

// keep copies one run. An earlier attempt may have left a part of it, and
// logs and spans written twice would be read twice, so a repeated copy
// starts from nothing.
func (s *Service) keep(ctx context.Context, waiting *Run) error {
	run := widened(waiting)

	if err := s.repo.Begin(ctx, run.ID); err != nil {
		return fmt.Errorf("archive: begin run %s: %w", run.ID, err)
	}

	copied, err := s.copyOnce(ctx, &run)
	if err != nil {
		cause := fmt.Errorf("archive: copy run %s: %w", run.ID, err)
		// A shutdown is no failure of the run: the next leader takes it at
		// once and starts over.
		if ctx.Err() != nil {
			return cause
		}

		return errors.Join(cause, s.repo.Failed(ctx, run.ID, s.now().Add(pause(run.Attempts)), err.Error()))
	}

	if err := s.repo.Done(ctx, run.ID, s.now(), copied); err != nil {
		return fmt.Errorf("archive: finish run %s: %w", run.ID, err)
	}

	return nil
}

func (s *Service) copyOnce(ctx context.Context, run *Run) (Copied, error) {
	if run.Attempts > 0 {
		if err := s.stores.Remove(ctx, run); err != nil {
			return Copied{}, fmt.Errorf("clear the previous attempt: %w", err)
		}
	}

	copied, err := s.stores.Copy(ctx, run)
	if err != nil {
		return Copied{}, fmt.Errorf("telemetry: %w", err)
	}

	return copied, nil
}

// widened is the run with the margins of its telemetry.
func widened(run *Run) Run {
	out := *run
	out.Start, out.End = run.Start.Add(-margin), run.End.Add(margin)

	return out
}

// pause doubles with every attempt already made.
func pause(attempts int) time.Duration {
	wait := retryFirst
	for range attempts {
		if wait *= 2; wait >= retryMax {
			return retryMax
		}
	}

	return wait
}

func (s *Service) storeLevel(store *Fill) Level {
	switch {
	case store.Used*100 >= store.Limit*int64(s.limits.StopPercent):
		return LevelFull
	case store.Used*100 >= store.Limit*int64(s.limits.WarnPercent):
		return LevelWarning
	default:
		return LevelOK
	}
}

// level is the worst level of the stores.
func (s *Service) level(fill []Fill) Level {
	order, worst := Levels(), 0
	for i := range fill {
		worst = max(worst, slices.Index(order, s.storeLevel(&fill[i])))
	}

	return order[worst]
}

// Status is how full the archive is and how many runs it holds.
func (s *Service) Status(ctx context.Context) (Status, error) {
	now := s.now()

	counts, err := s.repo.Counts(ctx, now.Add(-settle), now)
	if err != nil {
		return Status{}, fmt.Errorf("archive: counts: %w", err)
	}

	fill, err := s.stores.Fill(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("archive: fill: %w", err)
	}

	stores := make([]Store, 0, len(fill))
	for i := range fill {
		stores = append(stores, Store{Fill: fill[i], Level: s.storeLevel(&fill[i])})
	}

	return Status{Level: s.level(fill), Counts: counts, Stores: stores}, nil
}
