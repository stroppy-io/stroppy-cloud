//go:build stand

package packs_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/ctx"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
)

const (
	standLabel  = "stroppy.stand-test"
	pauseImage  = "registry.k8s.io/pause:3.10"
	probeImage  = "curlimages/curl:8.23.0"
	readyWithin = 4 * time.Minute
	loadWithin  = 20 * time.Minute
	// outsideNumber is the stand whose database runs beside it.
	outsideNumber = 110
)

var serverIsDown = regexp.MustCompile(`(?m)^(pg|mysql|pgbouncer)_up(\{[^}]*\})? 0$`)

// The stands of the databases on real servers: every container
// starts with the command, the files and the environment its machine would
// get, becomes ready by its own check and answers its metrics. A machine is
// a network namespace with an address, as on the stand its containers share
// one. Every stand has a network of its own: `make test-stands`.
func TestStandsComeUp(t *testing.T) {
	t.Parallel()

	for n, tc := range []struct {
		test   string
		inputs map[string]any
	}{
		{"tpcc-cockroach", map[string]any{"nodes": "1"}},
		{"tpcc-cockroach", map[string]any{"nodes": "3"}},
		{"tpcc-picodata", nil},
		{"tpcc-picodata", map[string]any{"copies": 2, "version": "26.1"}},
		{"tpcc-ydb", nil},
		{"tpcc-mysql", nil},
		{"tpcc-mysql", map[string]any{"copies": "async", "proxy": true}},
		{"tpcc-mysql", map[string]any{"copies": "semi_sync", "version": "8.0"}},
		{"tpcc-mysql", map[string]any{"copies": "group", "proxy": true}},
		{"tpcc-mariadb", nil},
		{"tpcc-mariadb", map[string]any{"copies": "async", "proxy": "proxysql"}},
		{"tpcc-mariadb", map[string]any{"copies": "async", "proxy": "maxscale"}},
		{"tpcc-mariadb", map[string]any{"copies": "semi_sync"}},
		{"tpcc-mariadb", map[string]any{"copies": "galera", "proxy": "proxysql"}},
		{"tpcc-mariadb", map[string]any{"copies": "galera", "proxy": "maxscale"}},
		{"tpcc-pgbouncer", nil},
		{"tpch-mpp", nil},
		{"tpch-mpp", map[string]any{"release": "greenplum-6.27.1"}},
	} {
		t.Run(fmt.Sprintf("%s%v", tc.test, tc.inputs), func(t *testing.T) {
			t.Parallel()

			stand := dockerStandOf(t, n, tc.test, tc.inputs, nil)
			stand.up(t)
		})
	}
}

// Every load on every database it is offered on: one server each,
// the loads one after another, run by the test's own run() with the real
// stroppy on tiny data.
func TestLoadsRun(t *testing.T) {
	t.Parallel()

	type load struct {
		test    string
		inputs  map[string]any
		without []string
	}

	short := func(extra map[string]any) map[string]any {
		out := map[string]any{"vus": 4, "duration": "5s"}
		maps.Copy(out, extra)

		return out
	}
	loads := []load{
		{"tpcb-server", short(map[string]any{"branches": 1}), []string{"noop"}},
		{"tpcb-server", short(map[string]any{"branches": 1, "procedures": true}), []string{"picodata", "ydb", "pg-noop", "noop"}},
		{"tpcc-server", short(map[string]any{"warehouses": 1}), []string{"pg-noop", "noop"}},
		{"tpcc-server", short(map[string]any{"warehouses": 1, "procedures": true}), []string{"picodata", "ydb", "pg-noop", "noop"}},
		{"banking-server", short(map[string]any{"accounts": 10000}), []string{"orioledb", "cockroach", "ydb", "pg-noop", "noop"}},
		{"baseline-server", short(map[string]any{"rows": 1000}), []string{"picodata", "ydb"}},
		{"simple-server", short(nil), nil},
		{"execute-sql-server", short(nil), nil},
		{"tpch-server", map[string]any{"scale_factor": 0.01, "mode": "pass"}, []string{"pg-noop", "noop"}},
		{"tpcds-server", map[string]any{"scale_factor": 0.01, "whole": false}, []string{"cockroach", "picodata", "pg-noop", "noop"}},
	}

	// What the launch says beside the name of the database.
	brought := map[string]map[string]any{
		"own-image": {"image": "postgres:17"},
		"external": {
			"dsn":         fmt.Sprintf("postgresql://app:secret@%s:5432/app?sslmode=disable", outsideAddress(outsideNumber)),
			"drop_tables": true,
		},
	}

	for n, database := range []string{
		"postgres-17", "postgres-18", "orioledb", "mysql", "mariadb", "cockroach", "picodata", "ydb", "pg-noop", "own-image", "external", "noop",
	} {
		t.Run(database, func(t *testing.T) {
			t.Parallel()

			// The transactional loads share a server, and so do the analytic
			// ones: TPC-C and TPC-H both have a table named orders.
			for kind, group := range map[string][]load{"transactions": loads[:8], "analytics": loads[8:]} {
				t.Run(kind, func(t *testing.T) {
					raised := false

					for _, one := range group {
						if slices.Contains(one.without, database) {
							continue
						}

						inputs := maps.Clone(one.inputs)
						inputs["database"] = database
						maps.Copy(inputs, brought[database])

						runs := &dockerCtx{Fake: ctx.NewFake()}
						stand := dockerStandOf(t, 100+n, one.test, inputs, runs)

						if !raised {
							stand.outside = database == "external"
							stand.up(t)

							raised = true
						}

						t.Run(fmt.Sprintf("%s%v", one.test, one.inputs["procedures"] != nil), func(t *testing.T) { stand.run(t, runs) })
					}
				})
			}
		})
	}
}

// dockerStandOf is a test of a package bound to machines of this computer.
// n tells its network from the others'.
func dockerStandOf(t *testing.T, n int, test string, inputs map[string]any, runs *dockerCtx) dockerStand {
	t.Helper()

	limits := host.DefaultLimits()
	limits.Timeout = loadWithin
	evaluator := host.New(provider.Builtin(), limits, nil)
	loaded, bound := launched(t, evaluator, moduleOf(t, filepath.Join(testsRoot, test)), inputs)
	t.Cleanup(loaded.Stop)

	// A share of this computer, not a machine of the cloud.
	for i, machine := range bound.All {
		machine.Value.CPU, machine.Value.RAMGB = 2, 4
		machine.Value.IP = fmt.Sprintf("10.77.%d.%d", n, i+10)
	}

	bound.RefreshStand()
	t.Cleanup(decl.WithResolver(loaded.Thread, boundAddresses{bound}))

	stand := dockerStand{
		thread: loaded.Thread, loaded: loaded, bound: bound, dir: t.TempDir(),
		name: fmt.Sprintf("stand%d", n), subnet: fmt.Sprintf("10.77.%d.0/24", n),
	}
	if runs != nil {
		runs.stand = stand
	}

	return stand
}

// dockerCtx runs the containers of a test's run() for real; the rest of ctx
// is the fake's record.
type dockerCtx struct {
	*ctx.Fake

	stand dockerStand
	t     *testing.T
	count int
}

// run executes the test's own run() on the stand: it must end without a
// failure and record a number.
func (s dockerStand) run(t *testing.T, runs *dockerCtx) {
	t.Helper()

	runs.t = t
	impls := runs.Impls()
	impls[abi.ModCtx+".ctx.container"] = runs.container

	module, err := builtins.Module(abi.Default(), impls, abi.ModCtx)
	require.NoError(t, err)

	began := time.Now()
	_, err = starlark.Call(s.thread, s.loaded.Test.Run, starlark.Tuple{module["ctx"], s.loaded.Inputs, s.bound.St}, nil)
	require.Empty(t, runs.Failures())
	require.NoError(t, err)

	numbers := map[string]string{}

	for _, record := range runs.Records() {
		for key, value := range record {
			numbers[key] = value.String()

			if number, isNumber := starlark.AsFloat(value); isNumber && key != "errors" {
				require.Positive(t, number, key)
			}
		}
	}

	delete(numbers, "errors")
	require.NotEmpty(t, numbers, "nothing is measured")
	t.Logf("%v in %s", numbers, time.Since(began).Round(time.Second))
}

func (c *dockerCtx) container(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	c.t.Helper()

	machine, isMachine := decl.MachineOf(args["m"])
	require.True(c.t, isMachine)

	c.count++
	name := fmt.Sprintf("%s-run-%s-%d", c.stand.name, path.Base(c.stand.loaded.Test.Name), c.count)
	image, _ := starlark.AsString(args["image"])
	out, _ := starlark.AsString(args["out"])
	local := filepath.Join(c.t.TempDir(), "files")
	command := []string{"run", "--name", name, "--user", "0", "--network", "container:" + c.stand.name + "-" + machine.Name, "-v", out}

	for path, text := range texts(c.t, args["files"]) {
		require.NoError(c.t, os.MkdirAll(filepath.Dir(filepath.Join(local, path)), 0o755))
		require.NoError(c.t, os.WriteFile(filepath.Join(local, path), []byte(text), 0o644))
		command = append(command, "-v", filepath.Join(local, path)+":"+path+":ro")
	}

	for key, value := range texts(c.t, args["env"]) {
		command = append(command, "-e", key+"="+value)
	}

	quiet("rm", "-fv", name)
	defer quiet("rm", "-fv", name)

	log, err := exec.CommandContext(c.t.Context(), "docker", slices.Concat(command, []string{image}, words(c.t, args["args"]))...).CombinedOutput()
	if err != nil {
		tail := strings.Split(strings.TrimSpace(string(log)), "\n")
		c.t.Logf("%v: %s", words(c.t, args["args"]), strings.Join(tail[max(0, len(tail)-12):], "\n"))
	}

	saved := filepath.Join(local, "out")
	quiet("cp", name+":"+out, saved)

	written, _ := filepath.Glob(filepath.Join(saved, "*"))
	for _, path := range written {
		content, readErr := os.ReadFile(path)
		require.NoError(c.t, readErr)

		c.Files["/ws"+out+"/"+filepath.Base(path)] = string(content)
	}

	return builtins.NewObject(abi.TResult, "", starlark.StringDict{
		"ok": starlark.Bool(err == nil), "exit_code": starlark.MakeInt(0), "stderr_tail": starlark.String(""),
		"stdout": starlark.String(""), "out": starlark.String("/ws" + out),
	}, nil, nil, abi.Position{}), nil
}

// dockerStand is a bound stand as containers of the local Docker.
type dockerStand struct {
	thread *starlark.Thread
	loaded *host.Loaded
	bound  *bind.Bound
	dir    string
	// name is the stand's network and the start of its containers' names.
	name, subnet string
	// outside: a database runs beside the stand, which the test finds.
	outside bool
}

// container is a service or a job, as both are started alike.
type container struct {
	kind, key, image string
	on               *abi.Selector
	entrypoint, args []string
	cmd, env, files  starlark.Value
	mounts           map[string]string
	ulimits          map[string]int64
	security         []string
	after            []abi.Named
	// sshDir is where the peers of an ssh group find their keys.
	sshDir string
	ready  starlark.Value
	scrape string
}

// raiseOutside starts the database a test finds already running: it is on the
// stand's network and not on the stand.
func (s dockerStand) raiseOutside(t *testing.T) {
	t.Helper()

	name := s.name + "-outside"
	t.Cleanup(func() { quiet("rm", "-fv", name) })
	docker(t, "run", "-d", "--name", name, "--network", s.name, "--ip", outsideAddress(outsideNumber),
		"-e", "POSTGRES_USER=app", "-e", "POSTGRES_PASSWORD=secret", "-e", "POSTGRES_DB=app", "postgres:17")
	require.Eventually(t, func() bool {
		return exec.Command("docker", "exec", name, "pg_isready", "-h", "127.0.0.1", "-U", "app").Run() == nil
	}, readyWithin, time.Second)
}

func outsideAddress(stand int) string { return fmt.Sprintf("10.77.%d.200", stand) }

func (s dockerStand) up(t *testing.T) {
	t.Helper()

	// The first registered runs last: the containers are gone by then.
	t.Cleanup(func() { s.dropVolumes() })
	s.dropVolumes()
	docker(t, "network", "create", "--label", standLabel+"="+s.name, "--subnet", s.subnet, s.name)
	t.Cleanup(func() { quiet("network", "rm", s.name) })

	if s.outside {
		s.raiseOutside(t)
	}

	for _, machine := range s.bound.All {
		name := s.machine(machine)
		t.Cleanup(func() { quiet("rm", "-fv", name) })
		docker(t, "run", "-d", "--name", name, "--hostname", machine.Name, "--network", s.name, "--ip", machine.Value.IP, pauseImage)
	}

	// All at once: what evaluates a package has a minute.
	waiting := s.containers(t)
	given := map[string][]string{}

	for _, one := range waiting {
		for _, machine := range s.machines(one) {
			given[machine.Name+"/"+one.key] = s.arguments(t, one, machine)
		}
	}

	done := map[string]bool{}

	for len(waiting) > 0 {
		next := slices.IndexFunc(waiting, func(one container) bool {
			return !slices.ContainsFunc(one.after, func(before abi.Named) bool { return !done[before.Key] })
		})
		require.GreaterOrEqual(t, next, 0, "the order has a circle")

		one := waiting[next]
		waiting = slices.Delete(waiting, next, next+1)

		s.start(t, one, given)

		done[one.key] = true
	}

	// Some servers answer only once their cluster is formed.
	for _, one := range s.containers(t) {
		if one.scrape != "" {
			s.answersMetrics(t, one)
		}
	}
}

// machine is the container that holds a machine's network.
func (s dockerStand) machine(machine *bind.Machine) string { return s.name + "-" + machine.Name }

func (s dockerStand) machines(one container) []*bind.Machine {
	return decl.Select(s.bound.Roles[one.on.Role.Key], one.on)
}

func (s dockerStand) dropVolumes() {
	names, _ := exec.Command("docker", "volume", "ls", "-q", "--filter", "label="+standLabel+"="+s.name).Output()
	if found := strings.Fields(string(names)); len(found) > 0 {
		quiet(append([]string{"volume", "rm"}, found...)...)
	}
}

func (s dockerStand) containers(t *testing.T) []container {
	t.Helper()

	var out []container

	for _, service := range s.bound.Stand.Services {
		url, err := service.ScrapeURL()
		require.NoError(t, err)

		out = append(out, container{
			kind: "service", key: service.Key, image: service.Image, on: service.On, entrypoint: service.Entrypoint, args: service.Args,
			cmd: service.Cmd, env: service.Env, files: service.Files, mounts: service.Mounts, ulimits: service.Ulimits,
			security: service.SecurityOpt, after: service.After, ready: service.Ready, scrape: url, sshDir: service.SSHDir,
		})
	}

	for _, job := range s.bound.Stand.Jobs {
		out = append(out, container{
			kind: "job", key: job.Key, image: job.Image, on: job.On, entrypoint: job.Entrypoint, args: job.Args,
			cmd: job.Cmd, env: job.Env, files: job.Files, mounts: job.Mounts, ulimits: job.Ulimits,
			security: job.SecurityOpt, after: job.After,
		})
	}

	return out
}

// start runs a container on each of its machines at once, then waits for
// each: a member of a cluster is ready when the others are there.
func (s dockerStand) start(t *testing.T, one container, given map[string][]string) {
	t.Helper()

	machines := s.machines(one)
	began := time.Now()

	for _, machine := range machines {
		name := s.machine(machine) + "-" + one.key
		t.Cleanup(func() {
			if t.Failed() {
				logs, _ := exec.Command("docker", "logs", "--tail", "40", name).CombinedOutput()
				t.Logf("%s:\n%s", name, logs)
			}

			quiet("rm", "-fv", name)
		})
		docker(t, append([]string{"run", "-d", "--name", name}, given[machine.Name+"/"+one.key]...)...)
	}

	for _, machine := range machines {
		name := s.machine(machine) + "-" + one.key
		if one.kind == "job" {
			require.Equal(t, "0", docker(t, "wait", name), "job %s failed", name)

			continue
		}

		waitReady(t, name, words(t, one.ready))
	}

	t.Logf("%s ×%d in %s", one.key, len(machines), time.Since(began).Round(time.Second))
}

// answersMetrics asks as the agent does. An exporter answers without its
// server too, and says so in its own `<name>_up`.
func (s dockerStand) answersMetrics(t *testing.T, one container) {
	t.Helper()

	for _, machine := range s.machines(one) {
		require.Eventually(t, func() bool {
			body, err := exec.CommandContext(t.Context(), "docker", "run", "--rm", "--network", "container:"+s.machine(machine), probeImage,
				"-fsS", "--max-time", "10", one.scrape).Output()

			return err == nil && !serverIsDown.Match(body)
		}, time.Minute, time.Second, "%s on %s does not answer its metrics at %s", one.key, machine.Name, one.scrape)
	}
}

// arguments are what follows `docker run -d --name x`.
func (s dockerStand) arguments(t *testing.T, one container, machine *bind.Machine) []string {
	t.Helper()

	value := decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)
	written := func(given starlark.Value) starlark.Value {
		function, isFunction := given.(starlark.Callable)
		if !isFunction {
			return given
		}

		answer, err := starlark.Call(s.thread, function, starlark.Tuple{value}, nil)
		require.NoError(t, err, "%s on %s", one.key, machine.Name)

		return answer
	}

	out := []string{"--network", "container:" + s.machine(machine)}

	for name, text := range texts(t, written(one.env)) {
		out = append(out, "-e", name+"="+text)
	}

	for path, text := range texts(t, written(one.files)) {
		local := filepath.Join(s.dir, machine.Name, one.key, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(local), 0o755))
		require.NoError(t, os.WriteFile(local, []byte(text), 0o644))
		out = append(out, "-v", local+":"+path+":ro")
	}

	if one.sshDir != "" {
		out = append(out, "-v", s.identity(t)+":"+one.sshDir+":ro")
	}

	// A path of the machine is a volume: a job that mounts the same path
	// sees what the server wrote.
	for path, source := range one.mounts {
		volume := s.machine(machine) + "-" + strings.ReplaceAll(strings.Trim(source, "/"), "/", "-")
		quiet("volume", "create", "--label", standLabel+"="+s.name, volume)
		out = append(out, "-v", volume+":"+path)
	}

	for name, limit := range one.ulimits {
		if name == "nofile" {
			limit = min(limit, 524288)
		}

		out = append(out, "--ulimit", fmt.Sprintf("%s=%d:%d", name, limit, limit))
	}

	for _, option := range one.security {
		out = append(out, "--security-opt", option)
	}

	command := slices.Concat(words(t, written(one.cmd)), one.args)
	if len(one.entrypoint) > 0 {
		out = append(out, "--entrypoint", one.entrypoint[0])
		command = slices.Concat(one.entrypoint[1:], command)
	}

	return slices.Concat(out, []string{one.image}, command)
}

// identity is the directory of the key the stand's peers share.
func (s dockerStand) identity(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(s.dir, "ssh")
	key := filepath.Join(dir, "id_ed25519")

	if _, err := os.Stat(key); err == nil {
		return dir
	}

	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).Run())
	public, err := os.ReadFile(key + ".pub")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "authorized_keys"), public, 0o600))

	return dir
}

func waitReady(t *testing.T, name string, check []string) {
	t.Helper()

	if len(check) == 0 {
		return
	}

	switch check[0] {
	case "CMD":
		check = check[1:]
	case "CMD-SHELL":
		check = []string{"sh", "-c", strings.Join(check[1:], " ")}
	}

	ctx, cancel := context.WithTimeout(t.Context(), readyWithin)
	defer cancel()

	var last []byte

	for {
		out, err := exec.CommandContext(ctx, "docker", append([]string{"exec", name}, check...)...).CombinedOutput()
		if err == nil {
			return
		}

		if len(out) > 0 {
			last = out
		}

		running, _ := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Running}}", name).Output()
		require.NotEqual(t, "false", strings.TrimSpace(string(running)), "%s has exited", name)

		select {
		case <-ctx.Done():
			require.FailNow(t, name+" is not ready", "%s", last)
		case <-time.After(time.Second):
		}
	}
}

func words(t *testing.T, value starlark.Value) []string {
	t.Helper()

	var out []string

	switch list := value.(type) {
	case nil, starlark.NoneType:
	case *starlark.List:
		for i := range list.Len() {
			out = append(out, decl.Text(list.Index(i)))
		}
	default:
		require.FailNow(t, "want a list", "%s", value.Type())
	}

	return out
}

func texts(t *testing.T, value starlark.Value) map[string]string {
	t.Helper()

	out := map[string]string{}

	switch dict := value.(type) {
	case nil, starlark.NoneType:
	case *starlark.Dict:
		for _, item := range dict.Items() {
			out[decl.Text(item[0])] = decl.Text(item[1])
		}
	default:
		require.FailNow(t, "want a dict", "%s", value.Type())
	}

	return out
}

func docker(t *testing.T, args ...string) string {
	t.Helper()

	var failed bytes.Buffer

	command := exec.CommandContext(t.Context(), "docker", args...)
	command.Stderr = &failed
	out, err := command.Output()
	require.NoError(t, err, "docker %s: %s", args[0], failed.String())

	return strings.TrimSpace(string(out))
}

// quiet cleans up: what is already gone is no failure.
func quiet(args ...string) { _ = exec.Command("docker", args...).Run() }
