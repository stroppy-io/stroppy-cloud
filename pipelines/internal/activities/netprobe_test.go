package activities

import (
	"context"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNetProbeClassifiesOutcomes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closed.Addr().String()
	_ = closed.Close()

	start := time.Now()
	res, err := NetProbe(t.Context(), NetProbeRequest{
		Targets: []NetTarget{
			{Machine: "open", Address: ln.Addr().String()},
			{Machine: "closed", Address: closedAddr},
			// TEST-NET-1 (RFC 5737): routed nowhere, the SYN gets no answer.
			{Machine: "blackhole", Address: "192.0.2.1:5432"},
		},
		DialTimeout: 300 * time.Millisecond, Window: 1500 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("probe not bounded: %s", took)
	}
	if len(res.Pairs) != 3 {
		t.Fatalf("pairs %+v", res.Pairs)
	}
	if p := res.Pairs[0]; p.Outcome != NetOK || p.Attempts != 1 || p.Error != "" {
		t.Fatalf("open: %+v", p)
	}
	if p := res.Pairs[1]; p.Outcome != NetRefused || p.Attempts < 2 || !strings.Contains(p.Error, "refused") {
		t.Fatalf("closed port is retried within the window and refused: %+v", p)
	}
	switch p := res.Pairs[2]; p.Outcome {
	case NetTimeout:
	case NetOther:
		// A sandbox without a default route answers ENETUNREACH at once.
		t.Logf("blackhole answered at once (no route here): %s", p.Error)
	default:
		t.Fatalf("blackhole: %+v", p)
	}
}

// A service that listens on loopback only is reached by its neighbors on
// the machine, and by nobody else.
func TestNetProbeReachesALocalServiceOnLoopback(t *testing.T) {
	t.Parallel()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = listener.Close() }()

	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listens on %v", listener.Addr())
	}

	// 127.0.0.2 stands for the machine's address: nothing listens there.
	target := NetTarget{Machine: "front-1", Address: "127.0.0.2", Port: address.Port}
	local := target
	local.Local = true

	result, err := NetProbe(t.Context(), NetProbeRequest{
		Targets: []NetTarget{target, local}, DialTimeout: 300 * time.Millisecond, Window: 600 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	if from := result.Pairs[0]; from.Outcome != NetRefused {
		t.Errorf("another machine: %+v", from)
	}

	if beside := result.Pairs[1]; beside.Outcome != NetOK || beside.Attempts != 1 || beside.Error != "" {
		t.Errorf("a neighbor: %+v", beside)
	}
}

func TestNetProbeBoundsTheRequest(t *testing.T) {
	if _, err := NetProbe(t.Context(), NetProbeRequest{Targets: make([]NetTarget, probeMaxTargets+1)}); err == nil {
		t.Fatal("an unbounded request must be refused")
	}
}

func TestClassifyDialText(t *testing.T) {
	for in, want := range map[string]NetOutcome{
		"": NetOK,
		"context deadline exceeded (last dial error: dial tcp 10.0.0.3:5432: connect: connection refused)": NetRefused,
		"context deadline exceeded (last dial error: dial tcp 10.0.0.3:5432: i/o timeout)":                 NetTimeout,
		"dial tcp 10.0.0.3:5432: connect: no route to host":                                                NetOther,
	} {
		if got := ClassifyDialText(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestNetSnapshotWritesBoundedReport(t *testing.T) {
	t.Setenv("GRAPHENE_WORKSPACE", t.TempDir())
	res, err := NetSnapshot(t.Context(), NetSnapshotRequest{Label: "probe-db-1", Machine: "db-1", Context: []string{"db-2:5432 from db-1: timeout"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	// A failed run is explained by the host, not only its network: kernel and
	// system warnings since boot (soft lockups, OOM kills, watchdogs), the
	// processes with their niceness, memory pressure, how the containers
	// ended and the errors the database logged in its data directory.
	for _, want := range []string{
		"# network snapshot of db-1", "db-2:5432 from db-1: timeout", "$ ip route", "$ ss -ltnp", "$ cat /etc/sysctl.d/90-stroppy-*.conf",
		"$ journalctl -k -b", "$ journalctl -b", "$ ps -eo pid,ppid,ni,pri,psr,pcpu", "$ cat /proc/pressure/cpu", "$ cat /proc/meminfo",
		"$ docker ps -a", "OOMKilled", "find /data", "$ df -h", "du -xh --max-depth=4 /data",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("snapshot lacks %q", want)
		}
	}
	if res.Commands != len(snapshotCommands) {
		t.Fatalf("%+v", res)
	}
	if _, err := NetSnapshot(t.Context(), NetSnapshotRequest{Label: "../x"}); err == nil {
		t.Fatal("a label must not escape the snapshot directory")
	}
}

func TestCappedKeepsTheHead(t *testing.T) {
	c := &capped{max: 4}
	_, _ = c.Write([]byte("abcdef"))
	_, _ = c.Write([]byte("gh"))
	if got := c.String(); !strings.HasPrefix(got, "abcd") || !strings.Contains(got, "truncated: 4 more bytes") {
		t.Fatalf("%q", got)
	}
}

// A failing path is dialed again until the window closes — longer than an
// activity may stay silent — and every attempt is a heartbeat. The test
// counts the beats itself: Temporal delivers the worker's in batches. The
// refused target is port 0: the kernel refuses it without a listener, so no
// parallel test can take the port between a close and a dial.
func TestNetProbeHeartbeatsOnEveryAttempt(t *testing.T) {
	t.Parallel()

	var beats atomic.Int32

	ctx := context.WithValue(t.Context(), probeBeatKey{}, func(string) { beats.Add(1) })

	result, err := NetProbe(ctx, NetProbeRequest{
		Targets: []NetTarget{{Machine: "db-1", Address: "127.0.0.1:0"}}, DialTimeout: 100 * time.Millisecond, Window: 1500 * time.Millisecond,
	})
	require.NoError(t, err)
	require.Equal(t, NetRefused, result.Pairs[0].Outcome)
	require.GreaterOrEqual(t, beats.Load(), int32(2), "a beat at the first dial, then one at every re-dial")
}

// A target of the stand is a machine's address and a port: the probe dials
// the port on the address.
func TestNetProbeDialsTheTargetsPort(t *testing.T) {
	t.Parallel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	port := listener.Addr().(*net.TCPAddr).Port

	result, err := NetProbe(t.Context(), NetProbeRequest{
		Targets: []NetTarget{{Machine: "db-1", Address: "127.0.0.1", Port: port}}, DialTimeout: time.Second, Window: time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, NetOK, result.Pairs[0].Outcome, result.Pairs[0].Error)
}
