package application

import (
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/gopherex/xlog"
	"github.com/gopherex/xprobe"
)

func leaving(delay time.Duration) *Application {
	a := &Application{
		cfg: &Config{HTTP: HTTPConfig{StopDelay: delay}}, log: xlog.NewConsole(xlog.WithWriter(io.Discard)),
		ready: xprobe.NewBool(), fatal: make(chan error, 1),
	}
	a.ready.Set(true)

	return a
}

// The balancer learns about a stopping server later than the server itself:
// readiness drops at once, the listener closes only after the delay.
func TestLeave_NotReadyAtOnceServesForTheDelay(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		a, done := leaving(5*time.Second), make(chan error, 1)
		go func() { done <- a.leave() }()

		time.Sleep(5*time.Second - time.Millisecond)
		synctest.Wait()
		require.False(t, a.ready.Get())
		require.Empty(t, done, "the server left before the delay ended")

		time.Sleep(time.Millisecond)
		synctest.Wait()
		require.NoError(t, <-done)
	})
}

func TestLeave_FailureEndsTheDelay(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		a, started, errListener := leaving(5*time.Second), time.Now(), errors.New("listener")
		a.fatal <- errListener

		require.ErrorIs(t, a.leave(), errListener)
		require.Zero(t, time.Since(started))
	})
}
