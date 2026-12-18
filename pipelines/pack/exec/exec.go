// Package exec runs the Starlark host in a separate process: a pool of
// workers (the server binary with the pack-exec subcommand), each under an
// heap limit, spoken to over stdin/stdout in JSON lines. The parent sends
// a request and gets one response; a worker that times out,
// crashes or answers nonsense is killed and replaced.
package exec

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/logsql"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Operations.
const (
	OpEvaluate = "evaluate"
	OpTest     = "test"
	OpPreview  = "preview"
	// OpRoles answers what the stand asks of a launch: its roles and disks.
	OpRoles = "roles"
)

// Errors of the pool.
var (
	errPoolClosed = errors.New("pack pool is closed")
	errExceeds    = errors.New("exceeds")
	// ErrWorkerDied is a worker that exited before answering: it ran past
	// its memory limit or crashed. The pool replaced it.
	ErrWorkerDied = errors.New("pack worker died")
)

// bitsPerMB shifts a megabyte count into bytes.
const bitsPerMB = 20

// defaultBufferSize is a worker's line buffer when no output limit is set.
const defaultBufferSize = 1 << bitsPerMB

// Request is one operation over the closure.
type Request struct {
	Op      string         `json:"op"`
	Closure host.Closure   `json:"closure"`
	Package version.Module `json:"package"`
	Root    string         `json:"root,omitempty"`
	// Tests selects the cases of a test run (host.Selection; empty: all).
	Run      *spec.PackRun  `json:"run,omitempty"`
	Tests    host.Selection `json:"tests,omitempty"`
	Limits   host.Limits    `json:"limits"`
	MemoryMB int            `json:"memory_mb,omitempty"`
	// Logs is the VictoriaLogs the publication checks ask about LogsQL
	// (empty: no instance, the checks report every logs query unchecked).
	Logs logsql.Target `json:"logs,omitempty"`
}

// Response is the operation's answer.
type Response struct {
	OK      bool             `json:"ok"`
	Error   string           `json:"error,omitempty"`
	Eval    *host.EvalResult `json:"eval,omitempty"`
	Test    *host.TestResult `json:"test,omitempty"`
	Plan    *bind.Plan       `json:"plan,omitempty"`
	Roles   []bind.RoleNeed  `json:"roles,omitempty"`
	Refusal string           `json:"refusal,omitempty"`
	// BindReason names why the launch's own options could not bind the
	// stand (spec.BindingRefusalReasons); BindParams are what it names.
	BindReason string            `json:"bind_reason,omitempty"`
	BindParams map[string]string `json:"bind_params,omitempty"`
	Validation json.RawMessage   `json:"validation,omitempty"`
}

// PoolConfig shapes the pool.
type PoolConfig struct {
	// Exe is the worker binary (os.Executable() of the server); Args are
	// the subcommand's arguments before the flags.
	Exe  string
	Args []string
	// Size is the number of worker processes kept.
	Size int
	// Limits bound every evaluation inside the workers.
	Limits host.Limits
	// MemoryMB is a worker's memory bound, enforced by the kernel
	// (RLIMIT_DATA); the collector's limit sits just under it.
	MemoryMB int
	// Timeout bounds one request; zero = the evaluation limits' timeout
	// plus a minute.
	Timeout time.Duration
	// Env is appended to the workers' environment.
	Env []string
}

// DefaultMemoryMB is a worker's memory bound when the caller names none.
const DefaultMemoryMB = 2048

// Pool is the worker process pool. A worker process lives as long as the
// pool and is killed explicitly: never tied to one request's context.
type Pool struct {
	cfg    PoolConfig
	mu     sync.Mutex
	idle   chan *worker
	seen   int
	closed bool
}

// NewPool builds a pool; workers start on first use.
func NewPool(cfg PoolConfig) *Pool {
	if cfg.Size <= 0 {
		cfg.Size = 1
	}

	if cfg.Timeout == 0 {
		cfg.Timeout = cfg.Limits.Timeout + time.Minute
	}

	return &Pool{cfg: cfg, idle: make(chan *worker, cfg.Size)}
}

type worker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	err    chan error
}

// start launches one worker process.
func (p *Pool) start() (*worker, error) {
	args := append(append([]string{}, p.cfg.Args...), "--memory-mb", strconv.Itoa(p.cfg.MemoryMB))

	return startWorker(p.cfg.Exe, args, p.cfg.Env, p.cfg.Limits.MaxOutputBytes)
}

// startWorker launches the worker binary with its arguments and the
// environment. Split from the pool so the binary is a plain argument.
// A worker process outlives every request: it is started on the pool's
// own context and killed explicitly (die, discard), never by a request's
// cancellation.
func startWorker(binary string, args, env []string, maxOutput int) (*worker, error) {
	cmd := exec.CommandContext(context.Background(), binary)
	cmd.Args = append(cmd.Args, args...)
	cmd.Env = append(os.Environ(), env...)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("pack worker: stdin: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("pack worker: stdout: %w", err)
	}

	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("pack worker: %w", err)
	}

	// The reader's buffer is the output cap plus one: a longer line makes
	// ReadSlice fail with ErrBufferFull and the worker is discarded.
	size := maxOutput + 1
	if size <= 1 {
		size = defaultBufferSize
	}

	wrk := &worker{cmd: cmd, stdin: stdin, stdout: bufio.NewReaderSize(stdout, size), err: make(chan error, 1)}
	go func() { wrk.err <- cmd.Wait() }()

	return wrk, nil
}

// Do runs one request on a worker.
func (p *Pool) Do(ctx context.Context, req Request) (*Response, error) {
	wrk, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := p.roundTrip(ctx, wrk, req)
	if err != nil {
		p.discard(wrk)

		return nil, err
	}

	p.release(wrk)

	return resp, nil
}

// acquire hands out an idle worker, or starts one while a slot is free,
// or waits for one to come idle.
func (p *Pool) acquire(ctx context.Context) (*worker, error) {
	if p.isClosed() {
		return nil, errPoolClosed
	}

	select {
	case wrk := <-p.idle:
		return wrk, nil
	default:
	}

	if p.reserve() {
		wrk, err := p.start()
		if err != nil {
			p.unreserve()

			return nil, err
		}

		return wrk, nil
	}
	// Every worker is busy: wait for one.
	select {
	case wrk := <-p.idle:
		return wrk, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("pack worker: %w", ctx.Err())
	}
}

// isClosed reports whether the pool stopped handing out workers.
func (p *Pool) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.closed
}

// reserve takes the slot of a new worker; false when every slot is taken
// or the pool is closed.
func (p *Pool) reserve() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed || p.seen >= p.cfg.Size {
		return false
	}

	p.seen++

	return true
}

// unreserve gives a slot back: the worker it was taken for did not start.
func (p *Pool) unreserve() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.seen--
}

func (p *Pool) release(wrk *worker) { p.idle <- wrk }

// discard frees the worker's slot and kills it. A dead worker's stdin
// fails to close; that is expected, and the slot is freed regardless: a
// leaked slot is a pool that waits forever (measured: every later request
// hung after one worker died).
func (p *Pool) discard(wrk *worker) {
	p.unreserve()

	_ = errors.Join(wrk.stdin.Close(), wrk.cmd.Process.Kill())
}

func (p *Pool) roundTrip(ctx context.Context, wrk *worker, req Request) (*Response, error) {
	if p.cfg.Timeout > 0 {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, p.cfg.Timeout)
		defer cancel()
	}

	raw, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("pack worker: encode: %w", err)
	}

	done := make(chan error, 1)

	go func() {
		_, err := wrk.stdin.Write(append(raw, '\n'))
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			// The pipe is gone: the worker exited before the request landed.
			return nil, fmt.Errorf("%w: write: %w", ErrWorkerDied, err)
		}
	case <-ctx.Done():
		return nil, fmt.Errorf("pack worker: %w", ctx.Err())
	}

	type read struct {
		resp *Response
		err  error
	}

	answers := make(chan read, 1)

	go func() {
		line, err := wrk.stdout.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			answers <- read{err: fmt.Errorf("pack worker: response %w %d bytes", errExceeds, p.cfg.Limits.MaxOutputBytes)}

			return
		}

		if err != nil {
			// EOF or a broken pipe: the worker exited before answering.
			answers <- read{err: fmt.Errorf("%w: read: %w", ErrWorkerDied, err)}

			return
		}

		var resp Response
		if err := json.Unmarshal(line, &resp); err != nil {
			answers <- read{err: fmt.Errorf("%w: decode: %w", ErrWorkerDied, err)}

			return
		}

		answers <- read{resp: &resp}
	}()

	select {
	case r := <-answers:
		return r.resp, r.err
	case <-ctx.Done():
		return nil, fmt.Errorf("pack worker: %w", ctx.Err())
	case err := <-wrk.err:
		return nil, fmt.Errorf("%w: %w", ErrWorkerDied, err)
	}
}

// Close kills every worker.
func (p *Pool) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()

		return
	}

	p.closed = true
	p.mu.Unlock()

	for {
		select {
		case wrk := <-p.idle:
			if err := wrk.die(); err != nil {
				return
			}
		default:
			return
		}
	}
}

// die closes a worker's input and kills it.
func (wrk *worker) die() error { return errors.Join(wrk.stdin.Close(), wrk.cmd.Process.Kill()) }
