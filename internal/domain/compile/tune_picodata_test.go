package compile_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const picoConf = "/etc/stroppy/picodata.yaml"

// picoCase pins one instance per machine unless the params say otherwise:
// the per-core default is its own test (TestPicodataInstancePerCore).
func picoCase(version string, params map[string]any) tuneCase {
	if params == nil {
		params = map[string]any{}
	}
	if _, ok := params["instances_per_machine"]; !ok {
		params["instances_per_machine"] = 1
	}
	// TPC-C at 10 warehouses (1 GB) fits the smallest memtx the tests pick;
	// the default 100 does not fit a stock 2 GB arena, which the recipe
	// refuses (TestPicodataRefusesDataBeyondMemtx).
	segment := `{"name":"main","workload":{"script":"tpcc/tx","scale_factor":10},"run":{"executor":"constant-vus","vus":128,"duration":"10m"}}`
	return tuneCase{kind: catalog.Picodata, version: version, params: params, protocol: catalog.ProtoPicodata, segment: segment}
}

// Tuning auto starts one memtx instance per vCPU: a single 8-vCPU
// machine runs eight instances behind HAProxy, each with an eighth of the
// memory; stock keeps one.
func TestPicodataInstancePerCore(t *testing.T) {
	params := map[string]any{"instances_per_machine": 0, "haproxy": 1, "pgproto": true, "tiers": picoTiers(1, 1, nil)}
	out, _ := compileTuned(t, picoCase("26.2", params))
	if n := len(picoContainers(out)); n != 8 {
		t.Fatalf("%d picodata instances on 8 vCPU, want 8", n)
	}
	proxy := fileOf(out, "-haproxy", "/usr/local/etc/haproxy/haproxy.cfg")
	if strings.Count(proxy, "server db-1-") != 8 {
		t.Errorf("HAProxy does not spread the clients over the 8 instances:\n%s", proxy)
	}
	stock := map[string]any{"instances_per_machine": 0, "tuning": "stock", "tiers": picoTiers(1, 1, nil)}
	out, _ = compileTuned(t, picoCase("26.2", stock))
	if n := len(picoContainers(out)); n != 1 {
		t.Errorf("stock: %d instances, want 1", n)
	}

	// A 32-vCPU machine: 32 instances, and the init sidecar and HAProxy
	// that wait for all of them still fit spec.run@1.
	xl := picoCase("26.2", map[string]any{"instances_per_machine": 0, "haproxy": 1, "pgproto": true, "tiers": picoTiers(1, 1, nil)})
	xl.size = "XL"
	out, _ = compileTuned(t, xl)
	if n := len(picoContainers(out)); n != 32 {
		t.Fatalf("%d picodata instances on 32 vCPU, want 32", n)
	}
	// Every instance is a shard that sends its partial results to the
	// router: the virtual table limit grows with them.
	if init := picoInit(t, out); !strings.Contains(init, "sql_motion_row_max = 1600000") {
		t.Errorf("motion row limit not scaled to 32 shards:\n%s", init)
	}
	out.Spec.Provider.ProviderConfigName = "t-acme"
	raw, err := json.Marshal(out.Spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := schemas.New().Bake(context.Background(), "spec.run@1", raw); err != nil {
		if e, ok := errs.AsValidation(err); ok {
			t.Fatalf("spec.run@1: %s", validationText(e))
		}
		t.Fatal(err)
	}
}

// An analytic segment takes the rows of its largest table, not the OLTP
// per-instance rule; a scale the machine cannot hold is refused with the
// largest one that fits, and a limit the database sets itself is its choice.
func TestPicodataMotionRowsOfAnalyticWorkloads(t *testing.T) {
	tpch := func(sf float64) string {
		return fmt.Sprintf(`{"name":"main","workload":{"script":"tpch/tx","scale_factor":%g},"run":{"vus":1,"duration":"10m"}}`, sf)
	}
	base := func(segment string, size string, perMachine int, extra map[string]any) tuneCase {
		params := map[string]any{"instances_per_machine": perMachine, "haproxy": 1, "pgproto": true, "tiers": picoTiers(1, 1, nil)}
		for k, v := range extra {
			params[k] = v
		}
		c := picoCase("26.2", params)
		c.size, c.segment = size, segment
		return c
	}
	for _, tc := range []struct {
		name string
		tc   tuneCase
		want string
	}{
		{"SF 0.1 on M with 8 instances", base(tpch(0.1), "M", 8, nil), "sql_motion_row_max = 660134"},
		{"SF 1 on XL with 16 instances", base(tpch(1), "XL", 16, nil), "sql_motion_row_max = 6601337"},
		// SF 10 needs the arenas of all 32 instances to hold its data.
		{"an explicit limit is kept at SF 10", base(tpch(10), "XL", 32, map[string]any{"sql_motion_row_max": 7777, "tiers": picoTiers(32, 1, nil)}), "sql_motion_row_max = 7777"},
		{"stock leaves the engine default", base(tpch(10), "XL", 32, map[string]any{"tuning": "stock", "memtx_memory_mb": 1024, "tiers": picoTiers(32, 1, nil)}), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, _ := compileTuned(t, tc.tc)
			init := picoInit(t, out)
			if tc.want == "" {
				if strings.Contains(init, "sql_motion_row_max") {
					t.Errorf("stock sets the limit:\n%s", init)
				}
				return
			}
			if !strings.Contains(init, tc.want) {
				t.Errorf("no %q:\n%s", tc.want, init)
			}
		})
	}
}

func TestPicodataRefusesAScaleThatDoesNotFit(t *testing.T) {
	c := picoCase("26.2", map[string]any{"instances_per_machine": 0, "haproxy": 1, "pgproto": true, "tiers": picoTiers(1, 1, nil)})
	c.size = "XL"
	c.segment = `{"name":"main","workload":{"script":"tpch/tx","scale_factor":10},"run":{"vus":1,"duration":"10m"}}`
	_, _, err := compileTunedErr(t, c)
	reason, params := errs.ReasonOf(err)
	if reason != "picodata_scale_exceeds_memory" {
		t.Fatalf("SF 10 on XL with 32 instances: %v", err)
	}
	if params["max_scale_factor"] != "0.62" || params["instances_per_machine"] != "32" || params["memory_gb"] != "128" {
		t.Errorf("params %v", params)
	}
}

func picoTiers(instances, rf int, extra map[string]any) []any {
	t := map[string]any{"name": "default", "instances": instances, "replication_factor": rf}
	for k, v := range extra {
		t[k] = v
	}
	return []any{t}
}

// picoInit is the init sidecar's script.
func picoInit(t *testing.T, out compile.Output) string {
	t.Helper()
	for _, c := range out.Spec.Containers {
		if strings.HasSuffix(c.Name, "-init") {
			return strings.Join(c.Cmd, " ")
		}
	}
	t.Fatal("no init sidecar")
	return ""
}

func picoContainers(out compile.Output) []spec.Container {
	var cs []spec.Container
	for _, c := range out.Spec.Containers {
		if c.Kind == spec.ContainerKindDatabase && strings.Contains(c.Name, "-picodata") {
			cs = append(cs, c)
		}
	}
	return cs
}

func TestPicodataAutoMemtx(t *testing.T) {
	for _, tc := range []struct {
		version, size string
		perMachine    int
		want          string
	}{
		// ((RAM − max(2G, 8%)) / n − 256M system − 256M) / 1.15, down to 256M
		{"26.1", "S", 1, "11776M"},
		{"26.1", "M", 1, "25600M"},
		{"26.2", "L", 1, "51968M"},
		{"26.2", "M", 4, "5888M"},
		{"26.1", "L", 4, "12544M"},
		// 25.3 has no separate system arena
		{"25.3", "M", 1, "25856M"},
	} {
		t.Run(fmt.Sprintf("%s/%s/%d", tc.version, tc.size, tc.perMachine), func(t *testing.T) {
			c := picoCase(tc.version, map[string]any{"tiers": picoTiers(tc.perMachine, 1, nil), "instances_per_machine": tc.perMachine})
			c.size = tc.size
			out, eff := compileTuned(t, c)
			cs := picoContainers(out)
			if len(cs) != tc.perMachine {
				t.Fatalf("%d instances", len(cs))
			}
			for _, ct := range cs {
				if conf := fileOf(out, ct.Name, picoConf); !strings.Contains(conf, "    memory: "+tc.want+"\n") {
					t.Fatalf("%s: memtx not %s:\n%s", ct.Name, tc.want, conf)
				}
			}
			var cfg map[string]any
			for id, raw := range eff["db"] {
				if strings.HasPrefix(id, "cfg.picodata.yaml@") {
					_ = json.Unmarshal(raw, &cfg)
				}
			}
			if cfg["memtx_memory"] != tc.want {
				t.Fatalf("effective memtx_memory = %v", cfg["memtx_memory"])
			}
		})
	}
}

func TestPicodataExplicitMemtxWins(t *testing.T) {
	out, _ := compileTuned(t, picoCase("26.1", map[string]any{"tiers": picoTiers(1, 1, nil), "memtx_memory_mb": 8192}))
	if conf := fileOf(out, "-picodata", picoConf); !strings.Contains(conf, "    memory: 8192M\n") {
		t.Fatalf("param memtx lost:\n%s", conf)
	}
	c := picoCase("26.1", map[string]any{"tiers": picoTiers(1, 1, nil)})
	c.configs = map[string]map[string]json.RawMessage{"db": {"cfg.picodata.yaml@26.1": json.RawMessage(`{"memtx_memory":"4G"}`)}}
	out, _ = compileTuned(t, c)
	if conf := fileOf(out, "-picodata", picoConf); !strings.Contains(conf, "    memory: 4G\n") {
		t.Fatalf("config memtx lost:\n%s", conf)
	}
	if _, ok := out.Tuned["db"]["cfg.picodata.yaml@26.1"]["memtx_memory"]; ok {
		t.Fatal("auto recorded over an explicit key")
	}
}

func TestPicodataWALMode(t *testing.T) {
	for _, tc := range []struct {
		version, tuning string
		tier            map[string]any
		want            string // "" = no wal_mode key
	}{
		{"26.2", "auto", nil, "fsync"},
		{"26.2", "stock", nil, "write"},
		{"26.2", "auto", map[string]any{"wal_mode": "write"}, "write"},
		{"26.2", "stock", map[string]any{"wal_mode": "fsync"}, "fsync"},
		{"26.1", "auto", nil, ""},
		{"25.3", "auto", nil, ""},
		{"26.1", "auto", map[string]any{"wal_mode": "write"}, ""},
	} {
		t.Run(tc.version+"/"+tc.tuning, func(t *testing.T) {
			out, _ := compileTuned(t, picoCase(tc.version, map[string]any{"tiers": picoTiers(1, 1, tc.tier), "tuning": tc.tuning}))
			conf := fileOf(out, "-picodata", picoConf)
			switch {
			case tc.want == "" && strings.Contains(conf, "wal_mode"):
				t.Fatalf("wal_mode rendered on %s:\n%s", tc.version, conf)
			case tc.want != "" && !strings.Contains(conf, "      wal_mode: "+tc.want+"\n"):
				t.Fatalf("wal_mode not %s:\n%s", tc.want, conf)
			}
		})
	}
}

func TestPicodataBucketCount(t *testing.T) {
	tiers := []any{
		map[string]any{"name": "default", "instances": 1},
		map[string]any{"name": "cold", "instances": 1, "bucket_count": 9000, "can_vote": false},
	}
	out, _ := compileTuned(t, picoCase("26.1", map[string]any{"tiers": tiers, "default_bucket_count": 6000}))
	conf := fileOf(out, "db-1-picodata", picoConf)
	for _, want := range []string{
		"  default_bucket_count: 6000\n",
		"    default:\n      replication_factor: 1\n      can_vote: true\n      bucket_count: 6000\n",
		"    cold:\n      replication_factor: 1\n      can_vote: false\n      bucket_count: 9000\n",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("missing %q:\n%s", want, conf)
		}
	}
}

func TestPicodataSQLSettings(t *testing.T) {
	auto := []string{
		"sql_vdbe_opcode_max = 0", "sql_storage_cache_count_max = 200",
		"sql_storage_cache_size_max = 33554432",
	}
	one := append([]string{"sql_motion_row_max = 50000"}, auto...)
	for _, tc := range []struct {
		name    string
		version string
		params  map[string]any
		want    []string
		absent  []string
	}{
		{"single", "26.1", map[string]any{"tiers": picoTiers(1, 1, nil)}, append([]string{"sql_runtime_concurrency_max = 192"}, one...), nil},
		// Three instances: 50000 rows of the router's virtual table per instance.
		{"three-behind-haproxy", "26.2", map[string]any{"tiers": picoTiers(3, 3, nil), "haproxy": 1}, append([]string{"sql_runtime_concurrency_max = 64", "sql_motion_row_max = 150000"}, auto...), nil},
		{"25.3-has-no-concurrency", "25.3", map[string]any{"tiers": picoTiers(1, 1, nil)}, one, []string{"sql_runtime_concurrency_max"}},
		{
			"stock", "26.1",
			map[string]any{"tiers": picoTiers(1, 1, nil), "tuning": "stock"},
			[]string{"sql_vdbe_opcode_max = 0"},
			[]string{"sql_runtime_concurrency_max", "sql_storage_cache", "sql_motion_row_max"},
		},
		{
			"explicit", "26.1",
			map[string]any{"tiers": picoTiers(1, 1, nil), "tuning": "stock", "sql_runtime_concurrency_max": 500, "sql_storage_cache_size_max_mb": 8},
			[]string{"sql_runtime_concurrency_max = 500", "sql_storage_cache_size_max = 8388608"},
			[]string{"sql_motion_row_max"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, eff := compileTuned(t, picoCase(tc.version, tc.params))
			init := picoInit(t, out)
			for _, w := range tc.want {
				if !strings.Contains(init, "assert(pico.sql([[ALTER SYSTEM SET "+w+"]]))") {
					t.Fatalf("missing %q in:\n%s", w, init)
				}
			}
			for _, a := range tc.absent {
				if strings.Contains(init, a) {
					t.Fatalf("unexpected %q in:\n%s", a, init)
				}
			}
			if tc.name == "single" {
				var params map[string]any
				_ = json.Unmarshal(eff["db"]["db.picodata.params@1"], &params)
				if params["sql_runtime_concurrency_max"] != float64(192) {
					t.Fatalf("effective params: %v", params)
				}
			}
		})
	}
}

func TestPicodataInstancesPerMachine(t *testing.T) {
	for _, tc := range []struct {
		name      string
		instances int
		rf        int
		haproxy   int
		machines  int
	}{
		{"one-machine", 4, 1, 0, 1},
		{"three-machines", 12, 3, 1, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := map[string]any{"tiers": picoTiers(tc.instances, tc.rf, nil), "instances_per_machine": 4, "haproxy": tc.haproxy}
			out, _ := compileTuned(t, picoCase("26.2", params))
			dbMachines := 0
			for _, m := range out.Spec.Machines {
				if m.Role == "db" {
					dbMachines++
				}
			}
			if dbMachines != tc.machines {
				t.Fatalf("%d db machines", dbMachines)
			}
			cs := picoContainers(out)
			if len(cs) != tc.instances {
				t.Fatalf("%d instances", len(cs))
			}
			ports := map[string]bool{}
			names := map[string]bool{}
			for _, c := range cs {
				if !strings.HasPrefix(c.Name, c.Machine+"-picodata-") {
					t.Fatalf("container name %s", c.Name)
				}
				for _, p := range c.Ports {
					key := fmt.Sprintf("%s:%d", c.Machine, p.Host)
					if ports[key] {
						t.Fatalf("port %s taken twice", key)
					}
					ports[key] = true
				}
				// The image's PICODATA_PG_LISTEN would win over the file.
				if want := fmt.Sprintf("0.0.0.0:%d", c.Ports[1].Host); c.Env["PICODATA_PG_LISTEN"] != want {
					t.Fatalf("%s: PICODATA_PG_LISTEN %q, want %q", c.Name, c.Env["PICODATA_PG_LISTEN"], want)
				}
				conf := fileOf(out, c.Name, picoConf)
				if !strings.Contains(conf, "  failure_domain: {host: "+c.Machine+"}\n") {
					t.Fatalf("%s: no failure domain:\n%s", c.Name, conf)
				}
				// The peers are the first instance of every machine: enough
				// to join, and within the config's 64.
				// Beside the peers the config names the instance's own two
				// advertise addresses (iproto, pgproto).
				if peers := strings.Count(conf, "${ip:db-") - 2; peers != tc.machines {
					t.Fatalf("%s: %d peer addresses, want one per machine (%d):\n%s", c.Name, peers, tc.machines, conf)
				}
				if c.Mounts[0].Source == "/data/picodata" || names[c.Mounts[0].Source+c.Machine] {
					t.Fatalf("%s: shared instance directory %s", c.Name, c.Mounts[0].Source)
				}
				names[c.Mounts[0].Source+c.Machine] = true
			}
			for k := 0; k < 4; k++ {
				if !ports[fmt.Sprintf("db-1:%d", 4327+k)] || !ports[fmt.Sprintf("db-1:%d", 3301+k)] || !ports[fmt.Sprintf("db-1:%d", 8081+k)] {
					t.Fatalf("slot %d ports missing: %v", k, ports)
				}
			}
			if tc.haproxy == 0 {
				return
			}
			cfg := fileOf(out, "-haproxy", "/usr/local/etc/haproxy/haproxy.cfg")
			for m := 1; m <= tc.machines; m++ {
				for k := 0; k < 4; k++ {
					if !strings.Contains(cfg, fmt.Sprintf("${ip:db-%d}:%d check port %d ", m, 4327+k, 4327+k)) {
						t.Fatalf("haproxy misses db-%d:%d:\n%s", m, 4327+k, cfg)
					}
				}
			}
			for _, c := range out.Spec.Containers {
				if c.Kind == spec.ContainerKindProxy && len(c.DependsOn) != tc.instances {
					t.Fatalf("proxy waits for %v", c.DependsOn)
				}
			}
			if !strings.Contains(picoInit(t, out), "sql_runtime_concurrency_max = 50]]") {
				t.Fatal("12 endpoints at 128 VUs keep the floor of 50")
			}
		})
	}
}

func TestPicodataStockUnchanged(t *testing.T) {
	out, _ := compileTuned(t, picoCase("26.2", map[string]any{"tiers": picoTiers(1, 1, nil), "tuning": "stock"}))
	conf := fileOf(out, "db-1-picodata", picoConf)
	for _, want := range []string{"    memory: 2G\n", "      wal_mode: write\n", "      bucket_count: 3000\n", "  iproto:\n    listen: 0.0.0.0:3301\n"} {
		if !strings.Contains(conf, want) {
			t.Fatalf("missing %q:\n%s", want, conf)
		}
	}
	if strings.Contains(conf, "failure_domain") {
		t.Fatal("failure domain with one instance per machine")
	}
	if len(out.Tuned) != 0 {
		t.Fatalf("stock tuned: %v", out.Tuned)
	}
}

// memtx keeps every tuple in RAM: a TPC-C load the data tier's arenas cannot
// hold is refused before the run (1000 warehouses on one 128 GB machine
// failed its load with "Failed to allocate … for memtx_tuple").
func TestPicodataRefusesDataBeyondMemtx(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		warehouses int
		refused    bool
	}{
		// 100 GB × 1.2 tuple overhead against a ~102 GB arena.
		{"1000 warehouses on one XL", 1000, true},
		{"500 warehouses on one XL", 500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := picoCase("26.2", map[string]any{"tiers": picoTiers(1, 1, nil)})
			c.size = "XL"
			c.segment = fmt.Sprintf(`{"name":"main","workload":{"script":"tpcc/tx","scale_factor":%d},"run":{"executor":"constant-vus","vus":64,"duration":"10m"}}`, tc.warehouses)
			_, _, err := compileTunedErr(t, c)
			reason, params := errs.ReasonOf(err)
			if !tc.refused {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if reason != "picodata_data_exceeds_memtx" || params["data_gb"] != "120" || params["tier"] != "default" {
				t.Fatalf("reason %q %v (%v), want picodata_data_exceeds_memtx", reason, params, err)
			}
		})
	}
}

// An instance per vCPU on four XL machines is 128 instances, twice the 64
// peers the config takes: the peers are the first instance of each machine
// (TPC-C 1000 WH on Picodata, 4 nodes, RF 2, was refused by the schema).
func TestPicodataPeersStayWithinTheConfig(t *testing.T) {
	t.Parallel()
	c := picoCase("26.2", map[string]any{"instances_per_machine": 0, "haproxy": 1, "pgproto": true, "tiers": picoTiers(4, 2, nil)})
	c.size = "XL"
	out, _ := compileTuned(t, c)
	cs := picoContainers(out)
	if len(cs) != 128 {
		t.Fatalf("%d instances, want 128", len(cs))
	}
	if peers := strings.Count(fileOf(out, cs[0].Name, picoConf), "${ip:db-") - 2; peers != 4 {
		t.Fatalf("%d peers, want one per machine (4)", peers)
	}
}
