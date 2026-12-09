package run

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeTelemetry struct {
	mu       sync.Mutex
	points   []Point
	err      map[uuid.UUID]error
	calls    int
	progress *NativeProgress
}

func (f *fakeTelemetry) QPSSeries(_ context.Context, r Run, from, to time.Time, step time.Duration) ([]Point, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if !to.After(from) || step < minSeriesStep {
		panic("bad window")
	}
	if err := f.err[r.ID]; err != nil {
		return nil, err
	}
	return f.points, nil
}

func (f *fakeTelemetry) Progress(_ context.Context, _ Run) (NativeProgress, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.progress == nil {
		return NativeProgress{}, false
	}
	return *f.progress, true
}

func TestFinishStoresQPSSeries(t *testing.T) {
	repo, _, p := recoveryFixture()
	tel := &fakeTelemetry{points: []Point{{T: 1, V: 10}, {T: 2, V: 12}}}
	p.WithTelemetry(tel)
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusCompleted || len(repo.r.Summary.QPSSeries) != 2 || tel.calls != 1 {
		t.Fatalf("series not stored: status=%s series=%v calls=%d", repo.r.Status, repo.r.Summary.QPSSeries, tel.calls)
	}
}

func TestFinishSurvivesTelemetryFailure(t *testing.T) {
	repo, _, p := recoveryFixture()
	p.WithTelemetry(&fakeTelemetry{err: map[uuid.UUID]error{repo.r.ID: errOutage}})
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusCompleted || len(repo.r.Result) == 0 {
		t.Fatal("a metric store failure blocked finalization")
	}
	if repo.r.Summary.QPSSeries != nil {
		t.Fatal("a failed sample must stay unset for the backfill")
	}
}
