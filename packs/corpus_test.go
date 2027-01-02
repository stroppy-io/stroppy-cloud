// Package packs_test checks the shipped packages (packs/) and the shipped
// tests assembled from them (tests/).
package packs_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind/bindtest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const testsRoot = "../tests"

// module is a package or a test of the tree with everything it is built of.
type module struct {
	name    version.Module
	dir     string
	closure host.Closure
}

// moduleOf resolves the module of a directory over the packages of the tree.
func moduleOf(t *testing.T, dir string) module {
	t.Helper()

	name, resolved, err := resolve.Dir(t.Context(), resolve.DirSource{Root: "."}, dir)
	require.NoError(t, err)

	return module{name: name, dir: dir, closure: resolved.Closure}
}

func newHost() *host.Host { return host.New(provider.Builtin(), host.DefaultLimits(), nil) }

// shipped are the directories of the packages and of the tests.
func shipped(t *testing.T) ([]string, []string) {
	t.Helper()

	packages, err := filepath.Glob("stroppy/*/" + host.PackFile)
	require.NoError(t, err)
	tests, err := filepath.Glob(testsRoot + "/*/" + host.TestFile)
	require.NoError(t, err)
	require.NotEmpty(t, packages)
	require.NotEmpty(t, tests)

	for _, found := range [][]string{packages, tests} {
		for i, file := range found {
			found[i] = filepath.Dir(file)
		}
	}

	return packages, tests
}

// Every shipped package and test, and the fixture of the documentation, passes
// the checks of publication and its own *_test.star.
func TestEverythingPublishes(t *testing.T) {
	t.Parallel()

	packages, tests := shipped(t)
	known := stroppySeries(t)

	for _, dir := range slices.Concat(packages, tests, []string{testsRoot + "/testdata/s3-compat"}) {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()

			mod := moduleOf(t, dir)
			report, err := newHost().Evaluate(t.Context(), mod.closure, mod.name)
			require.NoError(t, err)

			for _, diagnostic := range report.Diagnostics {
				require.NotEqual(t, check.SevError, diagnostic.Severity, "%s", diagnostic)
			}

			requireSeries(t, known, report.Test)

			root, err := filepath.Abs(dir)
			require.NoError(t, err)
			result, err := newHost().TestPackage(t.Context(), mod.closure, mod.name, root, host.Selection{})
			require.NoError(t, err)

			for _, one := range result.Tests {
				require.True(t, one.OK, "%s: %s\n%s", one.Name, one.Error, one.Detail)
			}
		})
	}
}

// required are the inputs without which a test does not start.
func required(test string) map[string]any {
	if strings.HasSuffix(test, "-external") {
		return map[string]any{"dsn": "postgresql://app:secret@db.example:5432/app"}
	}

	return nil
}

// launches are the launches a test is checked on: its defaults, then every
// other option of every choice it offers, one at a time.
func launches(t *testing.T, mod module) []map[string]any {
	t.Helper()

	base := required(filepath.Base(mod.dir))
	loaded, err := newHost().Load(t.Context(), mod.closure, mod.name, base)
	require.NoError(t, err)

	defer loaded.Stop()

	out := []map[string]any{base}

	for _, input := range loaded.Test.Inputs {
		choice := input.Field.GetChoice()
		for _, option := range choice.GetOptions() {
			value := option.GetValue().GetStringValue()
			if value == choice.GetDefault().GetStringValue() {
				continue
			}

			launch := map[string]any{input.Key: value}
			maps.Copy(launch, base)

			// The address is spelled the way of the protocol.
			if _, outside := base["dsn"]; outside && value == "mysql" {
				launch["dsn"] = "app:secret@tcp(db.example:3306)/app"
			}

			out = append(out, launch)
		}
	}

	return out
}

// Every test is observed and drawn whole: each service of its stand answers
// metrics to the agent, itself or through its exporter, and stands on a
// link, no port is claimed twice, the test names what is under test, and the
// files each machine gets are written with the addresses of a bound stand.
func TestStandsAreObservedAndLinked(t *testing.T) {
	t.Parallel()

	_, tests := shipped(t)

	for _, dir := range tests {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()

			mod := moduleOf(t, dir)
			for _, inputs := range launches(t, mod) {
				t.Run(fmt.Sprint(inputs), func(t *testing.T) {
					t.Parallel()

					loaded, bound := launched(t, newHost(), mod, inputs)
					defer loaded.Stop()

					system, err := decl.SystemOf(loaded.Thread, loaded.Test, loaded.Inputs)
					require.NoError(t, err)
					require.NotEmpty(t, system, "the test names nothing under test")

					requireOrdered(t, loaded)
					requireObserved(t, bound)
					requireReadAhead(t, bound)
					requireKeptAlive(t, loaded.Thread, bound)
					requirePatient(t, loaded.Thread, bound)
					requireWritten(t, loaded.Thread, bound)
					requireLent(t, loaded.Thread, bound)
				})
			}
		})
	}
}

// unmetered are the servers without a Prometheus endpoint or an exporter:
// their containers' own metrics are what there is.  A standby coordinator
// takes no sessions: the acting one tells how far it is behind.
var unmetered = map[string]bool{"pg_noop": true, "own_image": true, "mpp_standby": true}

// outside is what watches a database that is not on the stand: there is
// nothing on the drawing to link it to.
const outside = "external_exporter"

// launched is a test with the given inputs, its stand bound to machines that
// have addresses and answering as on them.
func launched(t *testing.T, evaluator *host.Host, mod module, inputs map[string]any) (*host.Loaded, *bind.Bound) {
	t.Helper()

	loaded, err := evaluator.Load(t.Context(), mod.closure, mod.name, inputs)
	require.NoError(t, err)

	binding, err := bindtest.Every(loaded.Thread, loaded.Test, loaded.Inputs, "yandex", spec.Binding{}, bindtest.Reference())
	require.NoError(t, err)

	bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs,
		bind.Profile{Provider: "yandex", Name: "default", Region: "ru-central1"}, nil, binding, 1000)
	require.NoError(t, err)

	for i, machine := range bound.All {
		machine.Value.IP = fmt.Sprintf("10.77.0.%d", i+10)
	}

	return loaded, bound
}

// boundAddresses resolves a stand's references to the machines of a bound
// stand, as the deploy does.
type boundAddresses struct{ bound *bind.Bound }

func (a boundAddresses) Instances(_ string, sel *abi.Selector) ([]decl.Instance, error) {
	machines := decl.Select(a.bound.Roles[sel.Role.Key], sel)

	out := make([]decl.Instance, 0, len(machines))
	for _, machine := range machines {
		out = append(out, decl.Instance{IP: machine.Value.IP, Machine: machine.Value, Role: machine.Role})
	}

	return out, nil
}

func (a boundAddresses) InstanceIP(service string, sel *abi.Selector) (string, error) {
	instances, err := a.Instances(service, sel)
	if err != nil || len(instances) == 0 {
		return "", err
	}

	return instances[0].IP, nil
}

// requireOrdered plans the machines as a launch in Yandex Cloud does: a disk
// class the platform does not know stops there.
func requireOrdered(t *testing.T, loaded *host.Loaded) {
	t.Helper()

	binding, err := bindtest.Every(loaded.Thread, loaded.Test, loaded.Inputs, "yandex", spec.Binding{}, bindtest.Reference())
	require.NoError(t, err)

	_, err = bind.Preview(loaded.Thread, loaded.Test, loaded.Inputs, &spec.PackRun{
		Provider: spec.Provider{Kind: spec.ProviderYandex, CredentialsSecret: "cloud"}, Machines: spec.MachineDefaults{DiskType: "network-ssd", Zone: "ru-central1-d"},
		Limits: spec.PackLimits{MaxMachines: 1000}, Binding: binding,
	})
	require.NoError(t, err)
}

func requireObserved(t *testing.T, bound *bind.Bound) {
	t.Helper()

	linked, observed := map[string]bool{}, map[string]bool{}
	for _, service := range bound.Stand.Services {
		observed[service.Key] = service.Scrape != ""
	}

	for _, link := range bound.Stand.Links {
		linked[link.From.Key], linked[link.To.Key] = true, true
		// An exporter speaks for a server that has no metrics of its own.
		if link.Label == "metrics" && observed[link.From.Key] {
			observed[link.To.Key] = true
		}
	}

	for _, service := range bound.Stand.Services {
		// It has no metrics: it is alone on its machine, whose agent tells its load.
		require.True(t, observed[service.Key] || unmetered[service.Key], "nothing answers the metrics of service %s", service.Key)
		require.True(t, linked[service.Key] || service.Key == outside, "service %s stands on no link", service.Key)
	}
}

// journals are the mount points of the disks that hold nothing but a
// database's journal.
var journals = map[string]bool{"/wal": true, "/log": true}

// requireReadAhead holds every stand that gives a journal its own disk to
// reading it ahead: a standby that fell behind the load is served from that
// disk, and at the kernel's 128 KB at a time it never catches up.
func requireReadAhead(t *testing.T, bound *bind.Bound) {
	t.Helper()

	for _, role := range bound.Stand.Roles {
		for _, disk := range role.Disks {
			if !journals[disk.Mount] {
				continue
			}

			require.True(t, slices.ContainsFunc(bound.Stand.Hosts, func(setting *abi.HostSetting) bool {
				return setting.Kind == "unit" && setting.On.Role == role && strings.Contains(setting.Content, "--target "+disk.Mount+" ")
			}), "the journal disk %s of %s is not read ahead", disk.Mount, role.Key)
		}
	}
}

// idleLimit is how long Yandex Cloud remembers a silent TCP connection of a
// machine in a security group; a run's machines are all in one.
const idleLimit = 180

// requireKeptAlive holds the machines tuned for a server to speaking up on a
// silent connection before the cloud forgets it: what comes later is dropped,
// and the connection dies under a query that runs long. One end is enough, so
// proxies and runners are left as they boot.
func requireKeptAlive(t *testing.T, thread *starlark.Thread, bound *bind.Bound) {
	t.Helper()

	const knob = "net.ipv4.tcp_keepalive_time"

	for _, setting := range bound.Stand.Hosts {
		if setting.Kind != "sysctl" {
			continue
		}

		for _, machine := range decl.Select(bound.Roles[setting.On.Role.Key], setting.On) {
			values := setting.Values

			if setting.ValuesFn != nil {
				result, err := starlark.Call(thread, setting.ValuesFn, starlark.Tuple{decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)}, nil)
				require.NoError(t, err)

				values, err = decl.SysctlValues(result)
				require.NoError(t, err)
			}

			if written, isSet := values[knob]; isSet {
				seconds, err := strconv.Atoi(written)
				require.NoError(t, err)
				require.Less(t, seconds, idleLimit, "%s of %s", knob, machine.Name)
			}
		}
	}
}

// silence is how long a machine of Yandex Cloud was seen to lose its TCP while
// it carried the interconnect of a Greenplum: eight minutes at the most.
const silence = 480

// requirePatient holds the machines of the Greenplum family to keeping a
// connection through such a silence: the segment that gives up sooner ends a
// query of a run that is half a day old.
func requirePatient(t *testing.T, thread *starlark.Thread, bound *bind.Bound) {
	t.Helper()

	for _, setting := range bound.Stand.Hosts {
		serves := slices.ContainsFunc(bound.Stand.Services, func(service *abi.Service) bool {
			return strings.HasPrefix(service.Key, "mpp_") && service.On.Role == setting.On.Role
		})
		if setting.Kind != "sysctl" || !serves {
			continue
		}

		for _, machine := range decl.Select(bound.Roles[setting.On.Role.Key], setting.On) {
			result, err := starlark.Call(thread, setting.ValuesFn, starlark.Tuple{decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)}, nil)
			require.NoError(t, err)

			values, err := decl.SysctlValues(result)
			require.NoError(t, err)

			probes, err := strconv.Atoi(values["net.ipv4.tcp_keepalive_probes"])
			require.NoError(t, err)

			interval, err := strconv.Atoi(values["net.ipv4.tcp_keepalive_intvl"])
			require.NoError(t, err)

			require.Greater(t, probes*interval, 2*silence, "keepalive of %s", machine.Name)
		}
	}
}

// requireWritten evaluates what each machine gets — files, commands,
// environment — with the addresses of the bound stand.
func requireWritten(t *testing.T, thread *starlark.Thread, bound *bind.Bound) {
	t.Helper()

	defer decl.WithResolver(thread, boundAddresses{bound})()

	for _, service := range bound.Stand.Services {
		for _, machine := range decl.Select(bound.Roles[service.On.Role.Key], service.On) {
			value := decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)

			for _, written := range []starlark.Value{service.Files, service.Cmd, service.Env} {
				function, isFunction := written.(starlark.Callable)
				if !isFunction {
					continue
				}

				result, err := starlark.Call(thread, function, starlark.Tuple{value}, nil)
				require.NoError(t, err, "%s on %s", service.Key, machine.Name)

				if os.Getenv("STROPPY_PACK_SHOW_FILES") != "" {
					t.Logf("%s@%s %s", service.Key, machine.Name, result)
				}
			}
		}
	}
}

// lentServer is one server in ProxySQL's file: its address and how many
// connections the proxy may hold to it.
var lentServer = regexp.MustCompile(`address="([0-9.]+)",.* max_connections=(\d+)`)

// requireLent holds the proxies of a stand to a few connections per core of
// each server, together: the clients wait in the proxy, not as a thousand
// threads that fight for the server's cores.
func requireLent(t *testing.T, thread *starlark.Thread, bound *bind.Bound) {
	t.Helper()

	defer decl.WithResolver(thread, boundAddresses{bound})()

	const perCore, least = 4, 20

	for _, service := range bound.Stand.Services {
		files, isFunction := service.Files.(starlark.Callable)
		if service.Key != "proxysql" || !isFunction {
			continue
		}

		lent := map[string]int{}
		proxies := decl.Select(bound.Roles[service.On.Role.Key], service.On)

		for _, machine := range proxies {
			value := decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)

			result, err := starlark.Call(thread, files, starlark.Tuple{value}, nil)
			require.NoError(t, err)

			written, isDict := result.(*starlark.Dict)
			require.True(t, isDict)

			content, found, err := written.Get(starlark.String("/etc/proxysql.cnf"))
			require.NoError(t, err)
			require.True(t, found)

			text, isText := starlark.AsString(content)
			require.True(t, isText)

			for _, server := range lentServer.FindAllStringSubmatch(text, -1) {
				connections, err := strconv.Atoi(server[2])
				require.NoError(t, err)

				lent[server[1]] += connections
			}
		}

		require.NotEmpty(t, lent, "%s names no server", service.Key)

		for _, machine := range bound.All {
			if connections, isServer := lent[machine.Value.IP]; isServer {
				most := max(perCore*machine.Value.CPU, least) + len(proxies) - 1
				require.LessOrEqual(t, connections, most, "%s over all the proxies", machine.Name)
			}
		}
	}
}

// stroppyName is a stroppy series name.
var stroppyName = regexp.MustCompile(`\bstroppy_[a-z0-9_]+`)

// requireSeries finds every stroppy name of a test's metric expressions
// among the series stroppy writes: a renamed series leaves a chart empty,
// and nothing says so.
func requireSeries(t *testing.T, known map[string]bool, test *abi.TestManifest) {
	t.Helper()

	if test == nil {
		return
	}

	raw, err := json.Marshal(test)
	require.NoError(t, err)

	for _, name := range stroppyName.FindAllString(string(raw), -1) {
		// A failure of the stroppy package and the label of a step are no series.
		if name != "stroppy_failed" && name != "stroppy_step" {
			require.Contains(t, known, name, "names no series stroppy writes")
		}
	}
}

func stroppySeries(t *testing.T) map[string]bool {
	t.Helper()

	file, err := os.Open(filepath.Join("testdata", "stroppy-series.txt"))
	require.NoError(t, err)

	defer file.Close()

	known := map[string]bool{}

	lines := bufio.NewScanner(file)
	for lines.Scan() {
		if line := lines.Text(); line != "" && !strings.HasPrefix(line, "#") {
			known[line] = true
		}
	}

	require.NoError(t, lines.Err())

	return known
}
