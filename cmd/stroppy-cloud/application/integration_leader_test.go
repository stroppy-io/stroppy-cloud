//go:build integration

package application

import (
	"context"
	"math/rand/v2"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres"
)

// Two replicas over one database: only one leads at a time, the other takes
// over when the first stops, as in a rolling update.
func TestIntegrationLeaderOneAtATime(t *testing.T) {
	t.Parallel()

	key := rand.Int64()
	const retry = 100 * time.Millisecond

	var leading atomic.Int32

	var overlap atomic.Bool

	work := func(id int32, led *atomic.Bool) func(ctx context.Context) {
		return func(ctx context.Context) {
			if !leading.CompareAndSwap(0, id) {
				overlap.Store(true)
			}

			led.Store(true)
			<-ctx.Done()
			leading.CompareAndSwap(id, 0)
		}
	}

	var firstLed, secondLed atomic.Bool

	firstCtx, stopFirst := context.WithCancel(t.Context())
	firstDone := make(chan struct{})

	go func() {
		defer close(firstDone)
		postgres.NewLeader(testDB.Pool, key, retry).Lead(firstCtx, work(1, &firstLed))
	}()

	require.Eventually(t, firstLed.Load, 5*time.Second, 10*time.Millisecond)

	secondCtx, stopSecond := context.WithCancel(t.Context())
	secondDone := make(chan struct{})

	go func() {
		defer close(secondDone)
		postgres.NewLeader(testDB.Pool, key, retry).Lead(secondCtx, work(2, &secondLed))
	}()

	// The second replica waits while the first leads.
	time.Sleep(5 * retry)
	require.False(t, secondLed.Load(), "the second replica led while the first held the lock")

	stopFirst()
	<-firstDone

	require.Eventually(t, secondLed.Load, 5*time.Second, 10*time.Millisecond)
	require.False(t, overlap.Load(), "two replicas led at once")

	stopSecond()
	<-secondDone
}
