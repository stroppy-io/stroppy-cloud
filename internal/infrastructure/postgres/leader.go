package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// closeTimeout bounds ending a leader's session.
const closeTimeout = 5 * time.Second

// errHeldElsewhere is the lock held by another session.
var errHeldElsewhere = errors.New("leader: the lock is held by another replica")

// Leader runs work on one replica of an installation at a time: the holder
// of a session advisory lock on a connection taken out of the pool. The
// lock lives as long as that session, so a replica that dies or loses the
// database gives it up by itself, and a rolling update overlaps two
// replicas without running the work twice: the new one waits until the old
// one stops and closes its session.
type Leader struct {
	pool  *pgxpool.Pool
	key   int64
	retry time.Duration
}

// NewLeader is a leader over the pool for the lock key, trying for the lock
// and checking its session every retry.
func NewLeader(pool *pgxpool.Pool, key int64, retry time.Duration) *Leader {
	return &Leader{pool: pool, key: key, retry: retry}
}

// Lead blocks until ctx ends. Whenever it holds the lock it runs work with a
// context that ends when ctx ends or the session is lost, waits for work to
// return, and lets the lock go by closing the session.
func (l *Leader) Lead(ctx context.Context, work func(ctx context.Context)) {
	for ctx.Err() == nil {
		if conn, err := l.acquire(ctx); err == nil {
			l.hold(ctx, conn, work)
		}

		select {
		case <-ctx.Done():
		case <-time.After(l.retry):
		}
	}
}

// acquire is a session holding the lock; errHeldElsewhere when another
// session holds it.
func (l *Leader) acquire(ctx context.Context) (*pgx.Conn, error) {
	pooled, err := l.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("leader: acquire a connection: %w", err)
	}

	// The session leaves the pool: a pooled connection would keep the lock
	// for whatever borrowed it next.
	conn := pooled.Hijack()

	var held bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", l.key).Scan(&held); err != nil || !held {
		closeConn(ctx, conn)

		if err != nil {
			return nil, fmt.Errorf("leader: try the lock: %w", err)
		}

		return nil, errHeldElsewhere
	}

	return conn, nil
}

// hold runs work while the session answers, then closes the session.
func (l *Leader) hold(ctx context.Context, conn *pgx.Conn, work func(ctx context.Context)) {
	defer closeConn(ctx, conn)

	held, lost := context.WithCancel(ctx)
	defer lost()

	done := make(chan struct{})

	go func() {
		defer close(done)

		work(held)
	}()

	ticker := time.NewTicker(l.retry)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-held.Done():
			<-done

			return
		case <-ticker.C:
			if err := conn.Ping(held); err != nil {
				lost()
			}
		}
	}
}

// closeConn ends the session, and the lock with it, also when ctx has
// ended: that is when it matters most.
func closeConn(ctx context.Context, conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()

	_ = conn.Close(ctx)
}
