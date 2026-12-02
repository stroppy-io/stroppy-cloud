// Package exec runs the Starlark host in a separate process: a pool of
// workers (the server binary with the pack-exec subcommand), each under an
// address-space limit, spoken to over stdin/stdout in JSON lines. The
// parent sends a request and gets one response; a worker that times out,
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
	"sync"
	"time"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Operations.
const (
	OpEvaluate = "evaluate"
	OpTest     = "test"
)

// Request is one operation over the closure.
type Request struct {
	Op       string         `json:"op"`
	Closure  host.Closure   `json:"closure"`
	Package  version.Module `json:"package"`
	Root     string         `json:"root,omitempty"`
	Limits   host.Limits    `json:"limits"`
	MemoryMB int            `json:"memory_mb,omitempty"`
}

// Response is the operation's answer.
type Response struct {
	OK    bool             `json:"ok"`
	Error string           `json:"error,omitempty"`
	Eval  *host.EvalResult `json:"eval,omitempty"`
	Test  *host.TestResult `json:"test,omitempty"`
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
	// MemoryMB is the address-space limit of a worker (RLIMIT_AS).
	MemoryMB int
	// Timeout bounds one request; zero = the evaluation limits' timeout
	// plus a minute.
	Timeout time.Duration
	// Env is appended to the workers' environment.
	Env []string
}

// Pool is the worker process pool.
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
	args := append(append([]string{}, p.cfg.Args...), "--memory-mb", fmt.Sprint(p.cfg.MemoryMB))
	cmd := exec.Command(p.cfg.Exe, args...)
	cmd.Env = append(os.Environ(), p.cfg.Env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("pack worker: %w", err)
	}
	// The reader's buffer is the output cap plus one: a longer line makes
	// ReadSlice fail with ErrBufferFull and the worker is discarded.
	size := p.cfg.Limits.MaxOutputBytes + 1
	if size <= 1 {
		size = 1 << 20
	}
	w := &worker{cmd: cmd, stdin: stdin, stdout: bufio.NewReaderSize(stdout, size), err: make(chan error, 1)}
	go func() { w.err <- cmd.Wait() }()
	return w, nil
}

// Do runs one request on a worker.
func (p *Pool) Do(ctx context.Context, req Request) (*Response, error) {
	w, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := p.roundTrip(ctx, w, req)
	if err != nil {
		p.discard(w)
		return nil, err
	}
	p.release(w)
	return resp, nil
}

func (p *Pool) acquire(ctx context.Context) (*worker, error) {
	select {
	case w := <-p.idle:
		return w, nil
	default:
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("pack pool is closed")
	}
	if p.seen < p.cfg.Size {
		w, err := p.start()
		if err != nil {
			p.mu.Unlock()
			return nil, err
		}
		p.seen++
		p.mu.Unlock()
		return w, nil
	}
	p.mu.Unlock()
	// Every worker is busy: wait for one.
	select {
	case w := <-p.idle:
		return w, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *Pool) release(w *worker) { p.idle <- w }

func (p *Pool) discard(w *worker) {
	_ = w.stdin.Close()
	_ = w.cmd.Process.Kill()
	p.mu.Lock()
	p.seen--
	p.mu.Unlock()
}

func (p *Pool) roundTrip(ctx context.Context, w *worker, req Request) (*Response, error) {
	if p.cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.cfg.Timeout)
		defer cancel()
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		_, err := w.stdin.Write(append(raw, '\n'))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("pack worker: write: %w", err)
		}
	case <-ctx.Done():
		return nil, fmt.Errorf("pack worker: %w", ctx.Err())
	}
	type read struct {
		resp *Response
		err  error
	}
	ch := make(chan read, 1)
	go func() {
		line, err := w.stdout.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			ch <- read{err: fmt.Errorf("pack worker: response exceeds %d bytes", p.cfg.Limits.MaxOutputBytes)}
			return
		}
		if err != nil {
			ch <- read{err: fmt.Errorf("pack worker: read: %w", err)}
			return
		}
		var resp Response
		if err := json.Unmarshal(line, &resp); err != nil {
			ch <- read{err: fmt.Errorf("pack worker: decode: %w", err)}
			return
		}
		ch <- read{resp: &resp}
	}()
	select {
	case r := <-ch:
		return r.resp, r.err
	case <-ctx.Done():
		return nil, fmt.Errorf("pack worker: %w", ctx.Err())
	case err := <-w.err:
		return nil, fmt.Errorf("pack worker exited: %w", err)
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
		case w := <-p.idle:
			_ = w.stdin.Close()
			_ = w.cmd.Process.Kill()
		default:
			return
		}
	}
}
