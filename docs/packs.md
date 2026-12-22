# Packages: the Starlark platform and the registry

A test is a Starlark package: inputs, steps, measures, pages and the body
of the run are code; the core knows only the primitives. The design is
`.claude/out/v0.8.md` (§5–§13, §19, §21–§22); this page is how the
repository implements it today.

## Where things live

| Path | What |
|---|---|
| `pipelines/pack/abi` | every primitive of `@test`, `@stand`, `@source`, `@ui`, `@ctx`, `@testing` as typed Go descriptors (parameters, defaults, docs); the Go shapes and the manifest |
| `pipelines/pack/builtins` | Starlark values, descriptor-driven argument checking, module records |
| `pipelines/pack/decl` | constructor bodies; `input.*` on schemapb; lazy references; pages defaults; the manifest |
| `pipelines/pack/check` | the publication checks of §7.3 over the AST and the declarations |
| `pipelines/pack/ctx` | the recording fake of the `ctx` primitives (the interpreter gives them their acting bodies) |

| `pipelines/pack/testing` | `@testing`: stand fixtures, refusals, failures, golden files |
| `pipelines/pack/host` | the loader from a closure, limits, evaluate and test operations |
| `pipelines/pack/exec` | the `pack-exec` worker and the process pool (kernel-enforced memory bound, output cap) |
| `pipelines/pack/resolve` | MVS over a source; the `packs/` directory source |
| `packs/` | fixture packages: `stroppy/std`, `stroppy/postgres`, `stroppy/postgres-tpcc`, `stroppy/postgres-tpcb`, `stroppy/postgres-tpch`, `stroppy/postgres-tpcds`, `stroppy/tpcc-procs`, `stroppy/simple`, `stroppy/execute-sql`, `stroppy/baseline`, `stroppy/banking`, `stroppy/noop`, `stroppy/pg-noop`, `stroppy/external`, `stroppy/custom`, `stroppy/picodata`, `acme/s3-compat` |
| `internal/domain/packages` | the registry: areas, publication pipeline, isolation, yank |
| `internal/infrastructure/{executor,blobs}` | the pool behind the registry; content by sha256 |
| `internal/cli` | `stroppy-cloud pack` |
| `pipelines/pack/bind` | the binding of a stand's declaration to machines, services, jobs and resources (§8) |
| `pipelines/pack/provider` | the provider modules (`@provider/yandex`: buckets, managed databases) |
| `pipelines/internal/packrun` | the interpreter: the `stroppy-pack-run` pipeline that provisions, deploys, runs `run(ctx, i, st)`, collects and tears down |
| `pipelines/packruntest` | the simulated world of a pack run for tests: the registry door, the machines' files and programs, jobs, images |
| `pipelines/cmd/pack-run` | the `stroppy-pack-run` binary |
| `internal/domain/packrun` | the preparation of a run: the pinned closure, the tenant's provider, the limits, the run's registry token |

## The language in one breath

```python
load("@test",   "test", "input", "step", "measure", "failure", "minutes")
load("@stand",  "role", "service", "link")
load("@source", "metric", "avg")
load("@ui",     "pages", "section", "grid", "stat", "chart")

warehouses = input.int("warehouses", min = 1, max = 10000, default = 1000)
s_run = step("run", expected = lambda i: minutes(30))
tps   = measure("tps", unit = "reqps", better = "higher",
                series = metric("sum(rate(tx_total[30s]))"), result = avg(over = s_run))
broken = failure("broken", params = ["check"])

def stand(i, env):
    db = role("db")
    runner = role("runner", generator = True)
    return [db, runner, service("svc", on = db, image = "image:tag", ports = [8080]), link(runner, db)]

def run(ctx, i, st):
    r = ctx.container(st.runner.first(), "image:tag", args = ["--warehouses", str(i.warehouses)], step = s_run)
    if not r.ok:
        ctx.fail(broken, check = "exit %d" % r.exit_code)

x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps],
         failures = [broken], run = run,
         pages = pages(results = section("results", grid(stat(tps.value()), chart(tps.series())))))
```

Rules the checker enforces at publish (`pipelines/pack/check`):

- a key is `[a-z][a-z0-9_]*` and unique in its kind; `env`, `machines`,
  `links` are reserved for the stand;
- every object referenced anywhere is passed to `test(...)` (or returned by
  `stand`); nothing is passed twice; a variable named unlike its key is a
  warning (`s_load` for `load` is fine: a short kind prefix counts);
- every key has a text in `locales/en.json` and `locales/ru.json`:
  `tests.<key>`, `inputs.<path>`, `groups.<group>`, `steps.<key>`,
  `measures.<key>`, `alerts.<key>`, `files.<key>`, `failures.<key>`,
  `refusals.<key>`, `ranks.<key>`, `columns.<key>`, `sections.<key>`,
  `texts.<key>`, `rules.<key>` (form-wide and field rules alike). A
  package's words are its own locales over its closure's: a word it lacks
  comes from the first dependency, by address, that has it — except the
  words of an input. An input (`inputs.<path>`, `hints.<path>`) is named by
  the package that declared it, in every language, whatever test of
  whichever package the input is part of: a check of publication asks the
  words of the owner and refuses the package otherwise. Two tests of one
  package may take an input of one key from two engines (`version` of
  PostgreSQL and of CockroachDB) and each test reads its own engine's
  words. The server serves the words at
  `GET .../packs/{owner}/{name}/{version}/texts?lang=`: the merged words of
  the release (without a dependency's word for an input that has an owner)
  and, under `<test>/`, each test's own words of its inputs; the console
  reads a test's words for its card and its launch form, and a rendered
  page and a report carry the words of their test;
- MetricsQL and CEL parse (CEL is parsed, not resolved: the runtime
  declares the variables). LogsQL has no parser but VictoriaLogs' own: the
  server sends every logs query to the installation's VictoriaLogs
  (`/select/logsql/query` with `limit=0`, bounded by
  `infra.packs.logsql_timeout`, a traced client) and the instance's
  message is the diagnostic, with the expression's position. VictoriaLogs
  unreachable, or none configured (`infra.packs.victoria_logs_url`
  empty), never passes silently: the diagnostic is a warning naming the
  cause (`query_invalid` with `unchecked` = `victorialogs_unreachable` or
  `no_victorialogs`), the editor shows it, and a publish refuses on it
  with the cause. `stroppy-cloud pack test` without a server skips the
  validation and prints that warning for every logs query;
- the keyword arguments of `ctx.fail`, `refuse` and `fmt` match the
  declared parameters and the locale placeholders `{name}`;
- `i.<field>`, `st.<field>` and `env.<field>` exist.

Two names differ from the design text because Starlark reserves them:
`role(..., generator = True)` (not `load`) and `cols.workload` (not
`cols.load`); `@ui`'s file link is `file_link` (`@test` exports `file`).

Every surface of `pages(...)` has a default: `row` shows the first two
measures (a value each, and a sparkline where the measure has a series);
`results` shows every measure; `report` and `compare` take the effective
`results` — the declared one when there is it, else the default (a release
published with the bare `compare_auto` placeholder renders its results as
the comparison too); `overview` is empty; `sidebar` lists every input;
`tile` is the first measure.

**The run list.** The tenant's run list draws every package run the same
way, from the declarations of the test and nothing else. It shows which
configuration was tested, not every setting. The test names what is under
test: `system = {"Trino": "484", "Ranger": "2.9.0"}`, the main part first, or
a function of the inputs that answers such a dict. It is evaluated at the
launch and kept in the run, and runs compare only with runs of the same
parts and versions. A plain `system = "PostgreSQL"` goes over the value of
the first `system` input instead. The options the launch changed follow the
parts. An input says what it is with `facet`:

- `"system"`: a part that identifies the system (its version, the storage,
  the catalog). Always shown; the first one heads the line, under the name
  `system` gives, and takes the accent colour;
- `"option"`: a part the system may have (`ha`, `pgbouncer`,
  `replication`). Shown only when the launch changed its default;
- `"topology"`: how many of a part there are (`replicas`, `haproxy`,
  `nodes`). Never shown as an input: the stand line has the machines;
- `"scale"`: the size of the data (`warehouses`, `scale_factor`);
- `"workload"`: a parameter of the load (`streams`, a duration).

An input without a facet is a setting the list neither shows nor compares by
(tuning is the engine's, not the test's). `score = m` names the measure that
is the result of the test, one of its own measures: its value heads the
Results column, compared with the previous completed run of the same test
line whose inputs of every facet but `workload` are equal, and its `series`
is the trend. The value comes from what the run recorded, the series is only
the live trend. A score not every run gets has the word
`needs.<measure>`: what a run must do to get it ("one worker has to finish
every query of the set without errors"). A completed run without the score
shows it as the reason.

Every run of a line is shown with the declarations and the words of the
line's newest stable release, so a change of either reaches the history too;
a test the newest release dropped is shown by the pinned one. The cards come
with the list itself (`GET /t/{slug}/runs?cards=en`, `Run.card`,
`internal/domain/packpages/cards.go`): the page asks for nothing after it.
A test lists its `steps` in the order the run takes them: a live run's
stages in the list, its timeline and its progress follow that order.

**The picks of the Metrics tab.** The Metrics tab of a run is its explorer,
and `metrics = [pick(...), ...]` of `test(...)` is what the tab opens with:
the metrics that matter, in order, each already picked as if the reader had
clicked it. The explorer stays as it is — the same panels, a series table
under each, every other metric of the run one click away — and whatever the
reader picks or unpicks goes into the link as before. A test without picks
opens the tab with nothing picked. A pick has a key, whose word is
`metrics.<key>`, and exactly one source: `name`, a recorded metric of the
run read with `fn` (`value` or `rate`; without it a name that ends like a
counter is read as its rate and any other as its value), `by`
(labels that split it into lines; `machine` and `container` group by origin)
and `agg` (`sum`, the default, `avg`, `max`, `min`); or `expr`, a MetricsQL
expression of the run that aggregates by itself and takes none of the three.
Several lines of one expression are told apart by a label each one sets with
`label_replace`, named for what it splits, as the explorer then reads them:
`quantile=0.95`, `errors=terminal`, `rows=returned`, `threads=running`. Join
the lines with the query's own `or` (`" or ".join([...])`): Starlark's `or`
between two literals answers the first one alone. A name that ends like a
counter's and is counted, not summed up (`pg_stat_activity_count`), says
`fn = "value"`.
`std` gives every workload test seven picks — transactions per second,
queries per second, transactions by type, latency at three quantiles, errors
per second, the processor load and the memory of the machines — and an
engine adds its own as the list `metrics` of its struct: the PostgreSQL
family (sessions by state, cache hit ratio, rows per second, replication
lag), MySQL and MariaDB (threads by kind, the InnoDB buffer pool hit ratio,
slow queries), CockroachDB (transactions by outcome, statements by kind,
statement latency p95, processor load), Picodata (queries per second, query
latency p95, transaction conflicts) and YDB (node load). The server answers
the run's picks with the metric names (`picks` of `metrics:names`, their words
in the `locale` asked) and reads an expression through `metrics:series?expr=`.
A worker released before this parameter refuses a package that uses it:
publish such packages only after the release that knows the parameter.

A service or a job also says how its container runs. `mounts` names, for
each container path, a disk of its role and a clean path under it
(`{"/var/lib/postgresql/data": "data/pg"}`): the platform owns the host
side — a directory under the disk's mount point on a machine it created —
so a package never binds a host path of its own. A brought machine has no
disk of the platform's: a mount on it lands in
`<data_dir>/stroppy/<disk>/<path>`, where `data_dir` is the directory its
owner gave when adding the machine over ssh (`data_dir` of
`StandSSHMachine`, a clean absolute path outside the system directories,
`spec.ValidMountPoint`); it rides on the agent record as the label
`data-dir`. A brought machine without one refuses a mount. Mounts are
leaves: none lies under another mount of the same role — among the
services and jobs, and against what a kept service still writes. Before
the container exists the platform creates every directory itself and
proves it on the machine: a filesystem is mounted at the disk's mount
point (on a brought machine: the owner's data directory is a real
directory that resolves to itself), and the path resolves to itself, a real directory, through no
symlink; anything else refuses the container. A disk mounts outside the
system directories. `restart` is `always` or `on-failure` (a job never
restarts); `ulimits` accepts finite `nofile`, `nproc`, and `memlock` from
0 to 1048576, plus unlimited `memlock=-1`; `shm_size_mb` is at most 8192.
`security_opt` accepts `no-new-privileges` and `seccomp=unconfined`.
`memlock` and `seccomp=unconfined` are available only on machines created
for the current disposable run. Admission refuses them on brought,
reused, or kept stands. This does not enable privileged containers or
arbitrary host mounts.

Three facts of the language a stand of several machines needs:

- `svc.on(role).instances()` is the service's instance on every machine
  of the selection, in order — `inst.machine.name`, `inst.ip` — resolved at
  deploy, when the machines are bound. It is how a proxy lists its
  backends, an etcd cluster its peers and a Patroni cluster its hosts.
- `host.sysctl(values, on)` takes the values as a dict or as a function of
  the machine (`lambda m: {"vm.nr_hugepages": ...}`); the engine evaluates
  the function once per machine when the machines are bound, so a setting
  can follow the machine's memory.
- A `fmt`'s remote dependencies are explicit: a measure's value or series
  and a source go into the widget's `sources`, each under the placeholder
  it fills (`placeholder` on the public `PackSource`); an input, a label, a
  step, a duration or a literal stays in the params, and nothing there is
  a query. A literal dict is never read as a descriptor.

Every machine of a run reports its host whatever the package declares:
the platform starts `node_exporter` v1.12.1 on each one
(Prometheus' v1.12.1 image copied to `registry.stroppy.io/stroppy-io/node-exporter`
and pinned by digest, port 9100 on loopback only, the host's root mounted
read-only at `/host`, every collector that works on a stand turned on —
`pipelines/internal/packrun/hostexporter.go`) and the machine's executor
scrapes it like any service. On a brought machine whose stand keeps the
exporter of the run that deployed it, the run attaches to that one; port
9100 must be free on a brought machine otherwise. Containers share the
host's network, so binding refuses a launch whose stand claims one port of
a machine twice — two services, a service's metrics port (`scrape`), a
service the brought machine keeps, or 9100 (`bind.ErrPortConflict`,
`packs/ports_test.go` binds every test of every package at its defaults).

## `stroppy/std@v1`: products a test puts together

`packs/stroppy/std@v1` gives what to build on; how to build is the test's.
A product is a function in a file of its own (`postgres.star`, `trino.star`,
`minio.star`, …) that takes the roles it stands on and the products it
talks to, and answers `product(...)`: its service, port and protocol, the
exporter and setup jobs that come with it, and a link to every product it
was given. A product never adds a field to the form, chooses how many
machines there are, raises another product by itself or names the score. It
offers `fields` (ready inputs the test may take), `url`, `client` (how
stroppy speaks to the database), `VERSION` or `VERSIONS`.

| File | What |
|---|---|
| `product.star` | `product`, `to` (a connection), `assemble` (the stand's list) |
| `machine.star` | `database_host`: the kernel of a database machine |
| `postgres.star`, `orioledb.star`, `mysql.star` (MySQL and MariaDB), `cockroach.star`, `picodata.star`, `ydb.star` | databases |
| `mpp.star` | the Greenplum family: a coordinator and segment hosts |
| `pg_noop.star` | a server that answers and stores nothing: the ceiling of a load |
| `servers.star` | any of these databases as one server, chosen by name |
| `etcd.star`, `haproxy.star`, `proxysql.star` | what stands around them |
| `s3.star`, `s3r.star`, `minio.star`, `garage.star`, `seaweedfs.star`, `ceph.star` | object storage |
| `lakekeeper.star`, `ranger.star`, `trino.star` | the lakehouse |
| `stroppy.star`, `tpcc.star`, `tpch.star`, `tpcds.star`, `scripts.star` (TPC-B, banking, baseline, simple, own SQL) | the load and what its report yields |

The test holds the rest: roles and their counts, `stand`, steps, `run`,
measures, `score`, `system` and pages. The whole tests to start from:
`pgbench`, `tpcc-patroni`, `tpcc-mysql`, `tpcc-mariadb`, `tpcc-cockroach`,
`tpcc-picodata`, `tpcc-ydb`, `tpch-mpp`, `tpcds-trino-s3r`, `tpcds-trino-s3` (the storage is an input).
One server of any database, chosen in the form, under one load each: `tpcc`,
`tpcb`, `tpch`, `tpcds`, `banking@v1`, `baseline@v1`, `simple@v1`,
`execute-sql@v1`. A database stroppy cannot run a load on is not in that
test's list; the head of the file says why.
`packs/std_test.go` holds every test over std v1 to this: each service
answers metrics, itself or through its exporter (`pg_noop` alone has none),
and stands on a link, and the test names what is under test.

`make test-stands` brings the databases' stands up in the local Docker
(`packs/stand_docker_test.go`): real servers with the files, commands and
readiness checks a machine would get, each machine a network namespace of
its own, and every service asked for its metrics; an exporter must see its
server, not only answer. A new product, or another
way one of them is put together, adds its launch there. The same target runs
every load on every database it is offered on (`TestLoadsOfStdRun`): the
test's own `run()` with the real stroppy on tiny data.

What `system` answers is read by everyone who sees the run list: a version
is a string or a number of at most 64 characters, and the function gets the
inputs without those that hold a secret.

## Windows of a run

`step(key, expected, progress)` declares a kind of window: its words
(`steps.<key>`), its planned duration and where its progress comes from.
An action carries the window it is: `ctx.container`, `ctx.start`,
`ctx.command` and `ctx.sleep` take `step = s` and `name = "..."`. The
window opens when the action starts and closes when it ends — for
`ctx.start`, when the job ends. There is no other way to open a window,
so a window never stays open by mistake and never swallows what came
before or after it.

An action's window may carry its own plan: `expected = d` is the first
window's planned duration over the step's (`at(signal, s, expected = d)`
for a window a signal opens), since one run of a step may be longer than
another. A plan is an estimate for the launch form and the ETA, never a
limit: a step runs until its action ends, since a TPC-DS load or sequence
rightly takes days at a large scale. A run's only time bound is
`run_timeout`.

A step runs any number of times: each action is its own window, and
`name` tells the runs apart (`ctx.container(..., step = s_measure, name =
"vus%d" % vus)` in a loop). Windows may overlap: a background job's window
stays open while a host command's opens and closes.

One run of a tool can be split into windows by the tool's own signals:
`step = [s_load, at(STROPPY.step_started("warmup"), s_warmup), at(...,
s_measure)]` opens the first window with the action and every next one
when its source turns positive, each closing the one before. Knowing the
signals is the tool's business: a library wraps them once (`std`), a test
calls the wrapper.

A measure's `result = avg(over = s)` is computed over every finished
window of `s`: a step that ran three times has three results, each with
the window's name as its run. `ctx.record(values)` belongs to the window
opened last (open, else the last one), and takes that window's name;
`ctx.record(values, run = "...")` names the run itself. A failure is
placed the same way, and so is a saved file: `ctx.save` in a run of a
step keeps that run's file (artifact `file-<key>-<run>`); a `file`
source reads the last run's, or the one `labels = {"run": "..."}` names.
On a page a value's run is the label `run`: a
`measure_value` widget shows a frame per run and filters one with
`labels = {"run": "vus16"}`. The run's result the rating compares is the
last run of each measure.

`t.run(test, ctx)` runs `run()` on the fake ctx and returns the windows
as `{step, name}` in the order they opened; a measure whose result is
over a step no action opened fails the test.

A step's `progress` names two expressions: the one whose value is the
step's share of work (from 0 to 1) and the one counting its finished
activities. The window's start carries them, and the console reads them
from the metrics store while the step is open, at most once in every
`progress_interval`. The run's own workflow reports no progress: a step
that runs for hours adds nothing to the run's history while it runs
(below, under The interpreter).

## The launch form

`input.*` builds the launch form as a schemapb schema; the web console
renders it with the same form engine as every other schema. Kinds:
`int`, `float`, `bool`, `string`, `text`, `choice`, `duration`, `size`,
`json`, and the compound `object(fields)`, `list(item)`, `map(value)`,
`oneof(discriminator, variants)`, whose nested fields are `input.*` values
too. Kind options: `min`/`max` (inclusive), `gt`/`lt` (exclusive),
`one_of`, `not_in`, `multiple_of` for numbers; `min_len`, `max_len`,
`pattern`, `format`, `one_of`, `not_in`, `secret` for strings;
`min_items`, `max_items`, `unique`, `count` for lists; `min_entries`,
`max_entries` for maps; `strict` (default on) for objects.

Every kind takes the same field options:

| Option | Meaning |
|---|---|
| `default` | the value when the launch gives none; without it the field is required |
| `optional = True` | the field may stay unset; the record holds `None` |
| `group` | the form section; its title is `groups.<group>` |
| `when` | CEL over `root`; the field exists only while true |
| `rules` | `rule(cel, key)` over `this` (the value) and `root`; texts `rules.<key>` |
| `normalize` | CEL over `this` and `root` whose result replaces the value |
| `unit`, `examples`, `immutable`, `deprecated` | shown by the form |

A field's title is `inputs.<path>` and its optional explanation under the
field is `hints.<path>`: the key, then a nested field's key
after a dot (`inputs.segments.vus` for a field of a list's object item,
`inputs.mode.power` for a oneof variant). A list, a map and a oneof keep
their default on the input itself, so only a top-level one takes `default`;
a nested one gets its value from the parent's default. An object without a
default is its fields' defaults.

The record `i` has a field per input. An unset field, top-level or nested,
is `None`; objects, oneofs and maps are dictionaries, lists are lists.

## Stroppy runs and script parameters

`stroppy/std@v0` declares what a benchmark of a stroppy script asks for, so
a scenario package names only its scale and its own measures:

- `runs.star`: the `runs` list. Every item is one `stroppy run` (executor,
  VUs, duration or iterations, warm-up wait, query and drain timeouts,
  seed, step filters, extra flags, thresholds) and gets its own windows
  named after it. `steps` and `no_steps` offer the steps of the script and
  of the test's mode only.
- `scripts.star`: the script's parameters. They come from the stroppy
  release: `std@v0/stroppy_params.star` is generated from
  `stroppy probe -o json` of the image std pins
  (`packs/testdata/stroppy-probe.json`), with every parameter's type,
  default and limits. `scripts.star` decides only where a parameter applies
  (the driver that reads it, the named mode that allows it; an engine on
  the `gp` dialect — the Greenplum family — gets no unlogged tables) and adds the rules stroppy states in prose. A field keeps stroppy's default and passes
  a flag only when the launch changes it; a test that declares a field
  itself (its scale under its own name) keeps its own.
- `machines.star`: a class and a data disk per role, empty for the
  engine's choice.

An engine struct may carry what the shared benchmark asks of it beyond its
stand: `rules` (launch rules over `root`), `client_tls(i)` (the stroppy
container's membership in the stand's TLS group), `client_options(i)` (driver
options such as `caCertFile`), `probe_sql(i)` (a statement run once through
the workload's driver before the runs; the run fails with `probe_failed`
unless stroppy reports `completed`), `kept_steps(i)` (steps no run may
take, such as a brought database's `drop_schema`) and `tuning(i, st)`
(name -> text of the tuning that lives in no file, such as CockroachDB's
start flags). Every benchmark saves the run file `tuning`: the
configuration files of the stand's services and jobs as their first
machine got them, then the engine's `tuning`, shown on the run's overview
in the section "Tuning" (`docs/tuning/README.md`, rule 2).

The shared run-table row of a benchmark: subject, load, result, p99
latency and errors (`packs/rows_test.go`). The shared results page (a
test's `page` may replace it):
the headline, errors and load time; queries per second; the latency
percentiles of every transaction kind (`stroppy_tx_total_duration_bucket`
by `tx_name`, shown under `tx`); the report's counters `failed_iterations`,
`failed_queries` and `retries`, each a measure; the error rate of every
transaction kind. A host series carries no role: `machines.host_of(role)`
matches the node exporter of a created machine by its container name
`<run>-<role>-<n>-node-exporter`; a brought machine under another name is
not matched. Every `stroppy_*` name in a test's metric expressions is a
series stroppy writes: `packs/stroppy_series_test.go` checks it against
`packs/testdata/stroppy-series.txt`, the names read from production after
a stroppy release.

A new stroppy release:

```bash
docker run --rm ghcr.io/stroppy-io/stroppy:<tag> probe -o json | python3 -m json.tool --indent 1 > packs/testdata/stroppy-probe.json
STROPPY_PARAMS_UPDATE=1 go test ./packs -run TestStroppyParamsGenerated
```

then the tag goes into `_builds` of `std@v0/stroppy.star`, and a new
parameter's words into `std@v0/locales`.

## Stand inputs and placement

`input.json` preserves JSON objects and arrays as Starlark dictionaries and
lists; the package checks the domain shape itself, so a typed shape is an
`input.object` or `input.list` instead.
A package names no machine. The launch gives every role its machine
(see «Machines»); `env.machine(role)` reads it in `stand(i, env)` as
`role_machine{vcpu, ram_gb}` (None where it is unknown: publication checks,
or a brought machine without facts), and `st.<role>.vcpu`/`.ram_gb` read the
least machine of a bound role. A package shapes its stand or tuning on
them (Picodata: an instance per vCPU, the arena by RAM) or refuses a
workload the machine cannot hold (`machines.check_buffer`); it never asks
for a class.
`role(zone_spread = 3)` distributes created YC VMs across three distinct
profile zones in machine order. Admission counts the same placement when
allocating subnets; deployment callbacks read the allocated `machine.zone`.

A role's disk is sized by the launch or by what the workload takes:
`disk("data", need = workload.data_gb)` — `need` is a number or a function
of the inputs (my scale factor is 10000, so the disk needs 10000 GB). The
need is the size when the launch gives none, and the least size the disk
may have: a smaller one refuses the launch when the stand is bound, by the
platform's own refusal `disk_below_need` (`role`, `disk`, `need_gb`,
`have_gb`), on the launch's `machines.<role>.disks.<disk>`. A disk with no
need takes only the launch's size, and a launch that gives none is refused
(`pack_disk_not_sized`). The console words it in both languages; a package
asserts it with `t.refused(test, st, "disk_below_need")`. A refusal the platform raised
carries `platform` (the contract's `PackPlatformRefusal`); a package's own
carries none and is worded by its texts.

## SSH between benchmark services

Services with the same `ssh_group` use separate, randomly generated agent-local
identities. `ssh_dir` names the directory **inside the container** where the
platform mounts `id_ed25519`, `id_ed25519.pub` and `authorized_keys`. The
private key stays on the machine with mode `0600`; the workflow only receives
its path and the public key. Each peer's authorization is restricted to its
bound private IP. This is cluster identity, not an authorization boundary
against package code already allowed to execute commands on the host.

The MPP packages use this group for the coordinator and segments. The
coordinator config looks up the runner's bound IP with `role.instances()` in
a deployment callback. Its readiness allows 100 probes at 20-second intervals;
segments use 60 probes at the default five-second interval.

## TLS between benchmark services

`tls(group, dir, user = None)` makes a service, a job or a `ctx.container`
a member of the run's TLS group. The group's authority is made on the first
machine, by name, of its nodes (members without `user`), and its key never
leaves that machine. Every member makes its own key on its own machine; the
authority signs the public half and the workflow moves only certificates.
The platform mounts read-only into `dir`:

| Member | Files |
|---|---|
| node (`user` unset) | `ca.crt`, `node.crt`, `node.key` |
| client (`user = "root"`) | `ca.crt`, `client.root.crt`, `client.root.key` |

A node certificate serves and dials (server and client use) and names every
machine of the stand, the loopback and `localhost`, so a client that reaches a
node through a proxy verifies it too.
Three rules guard a group. It needs a node: the publication check
`tls_group_without_node` names a client of a group that has none, whose
authority would have no machine to be made on. A member's containers are this
run's: binding refuses a member of a reused role with `a member of a run's TLS
group needs a container this run creates`, because its services keep an
earlier run's certificates, so a kept secure stand is not reused by a later
run. A brought machine takes the certificates as a created one does. The
platform's files are the only ones under the member's directory: a declared
file at `<dir>/ca.crt`, `node.*` or `client.<user>.*` is refused before the
container is created. A client certificate's subject is the user. The names
follow CockroachDB's `--certs-dir`; other engines point their configuration at
the same paths. `st.<service>.tls` reads the membership back.

## PostgreSQL TPC-C report

`stroppy/postgres-tpcc`'s `tpcc` is the shared benchmark of `tpcc/tx` on
the `postgres` engine: every run of `runs` is one `stroppy run tpcc/tx`
with the `pg` driver that loads the warehouses, warms the base up (the
run's `warmup`, stroppy's own unmeasured traffic) and measures; the load
step is a window of its own before the measure window, and the run reads
its `report.json`. The package records `tpmc` only from `tpm_c` in a
successful `tpcc.compliance` payload of schema 1 inside the v4 run report.
A missing payload leaves the score absent; the package does not infer
efficiency from throughput. For runs where compliance applies, a false
mix or response-time verdict fails the check. The same test on every other
engine of the catalog goes through the benchmark alike.

## Commands

```bash
go build -o bin/stroppy-cloud ./cmd/stroppy-cloud/        # server + pack CLI + pack-exec
./bin/stroppy-cloud pack new acme/demo                    # a template: every test(...) parameter commented
./bin/stroppy-cloud pack test packs/stroppy/postgres-tpcc@v0
STROPPY_PACK_TEST_UPDATE=1 ./bin/stroppy-cloud pack test packs/acme/s3-compat@v0   # rewrite goldens
./bin/stroppy-cloud pack publish packs/acme/s3-compat@v0 --server http://localhost:18347 --token stc_... --tenant acme
./bin/stroppy-cloud pack publish packs/stroppy/std@v0 --server ... --token ...   # stroppy/*: a platform admin's token
```

Publishing into `stroppy/*` is our CI's: a platform admin mints a CI token
while signed in, never with a token (`POST /api/v1/admin/ci-tokens`, the
secret is shown once; revoke with
`POST /api/v1/admin/ci-tokens/{id}:revoke`). The token publishes and yanks
in the shared scope and has no other right (no tenant, no admin). CI:

```bash
STROPPY_TOKEN=<ci token> ./bin/stroppy-cloud pack publish packs/stroppy/std@v0 --server https://cloud.stroppy.io
```

`pack test` resolves the package's dependencies from the nearest `packs/`
tree (`--packs DIR` overrides), runs its `*_test.star` in a `pack-exec`
worker and reports every case. `STROPPY_PACK_TEST_UPDATE=1` rewrites the
golden files. Without a server there is no VictoriaLogs to ask: every logs
query is reported unchecked, as a warning, and never as validated. The
pipeline packages are tested too:

```bash
cd pipelines && go test ./pack/...
```

An input without a default (the launch fills it in) keeps the stand on the
form's defaults out of the publication checks, and the `st.*` field check
with it; every static check still runs, and the stand and the form are
checked when the inputs are known (`runs:validate`, the launch).


## The editor

The language server is `pipelines/pack/lsp` on `go.lsp.dev/protocol`; the
same server serves every client. It analyses Starlark with
`go.starlark.net/syntax` and the resolver, and knows the builtins from the
ABI descriptors (`pipelines/pack/abi`) — no hand-written stubs.

What it gives:

- completion by type: the parameters a builtin wants (a `test(...)`, a
  `page`, a `step`), the members of a record, the names in scope, the
  builtins and the dependencies' exports
- hover (signature and doc), signature help, inlay hints for the defaults
  of omitted `test(...)` / `pages(...)` parameters: one padded chip per
  parameter before the call's parenthesis, each keeping the separator the
  real argument would carry
- go-to-definition and references across the whole closure, `std` and the
  other dependencies included (read-only); rename inside the package
- diagnostics: the §7.3 publication checks and a live evaluation of the
  files as the editor holds them. A diagnostic carries the check's code
  and structured params (LSP `data`), never prose to show: the web editor
  renders the text from its locales (`packs.checks.<code>`, en and ru) and
  appends the tool's own detail (a parser's error, a test's output). One
  finding is one problem: the live diagnostics are the truth, an explicit
  Check adds only the test failures
- the command `stroppy.packTest` runs a test file or one case — the web
  editor's gutter icon calls it. There is no code lens: the editor shows
  no prose the server wrote
- formatting (buildtools) and semantic tokens

A file is analysed even when the resolver finds an undefined name: the
error is a diagnostic, the symbols, jumps and completion stay.

Clients:

- **CLI**: `stroppy-cloud pack lsp [dir] [--packs DIR]` speaks LSP over
  stdio; the dependencies come from the nearest `packs/` tree.
- **VS Code**: `editors/vscode` is a thin extension that spawns the CLI
  (`stroppyPack.serverPath`, `stroppyPack.packsRoot`). Install from the
  sources: `cd editors/vscode && npx @vscode/vsce package` or open the
  folder with «Extension Development Host».
- **JetBrains** (IntelliJ, PyCharm): LSP4IJ — Settings → Languages &
  Frameworks → Language Servers → add a server: command
  `stroppy-cloud pack lsp <dir>`, stdio, language mappings `starlark`
  (file patterns `*.star`, `*.bzl`). Nothing else: the server is a plain
  stdio LSP.
- **The web editor**: `web/src/components/packs` — the registry list
  (`/t/<slug>/packs`, Library → Packages in the sidebar; a table like the
  library's pages: search in the URL, the package with its description,
  the area, the latest version, how many, when; Edit on the row) and the editor at
  `/t/<slug/packs/edit?owner=O&name=N&version=V` (the latest version when
  `version` is omitted). The editor is an IntelliJ-like shell of the
  application's own (`ide/PackIde.tsx`: the main toolbar with the package,
  the version, what to run, Run, Check and Publish; the tool window
  stripes; the Project or Structure island, the editors, the Problems, Run
  or Find island; the status bar) over Monaco editors and VS Code's
  services from `@codingame/monaco-vscode-api` 37.6.1 with
  `monaco-languageclient` 11.0.3 (the client's declared peer range is
  `^37.6.0`): TextMate highlighting, models, keybindings, bulk edit, the
  language client — no part of VS Code's own interface. The services start
  once per application (`ide/services.ts`) and load with the page's first
  session (`ide/start.ts`); their stylesheets are adopted into the
  document only while the editor is mounted, because Grafana's Monaco
  (0.34, the other editors, in their own lazy chunks) styles the same class
  names. The session lives in one store (`ide/controller.ts`, read through
  `useIde`): the open tabs of up to two editor groups (split, drag between
  groups, kept in localStorage per package), the models (autosaved into
  the file system a moment after each change), the problems (the language
  server's diagnostics and the last check's findings), the tests and their
  last results (gutter run icons coloured by the result), the outline for
  the Structure window and the breadcrumbs, recent files and back/forward.
  The platform's locked lines of `run` come from the server's
  `stroppy/lockedLines` request and show as whole read-only lines between
  the source's (Monaco view zones); their inlay-hint form, for other
  clients, is dropped by the client's middleware. The keymap is IntelliJ
  IDEA's (`ide/keybindings.ts`): the editor half is contributed to Monaco,
  the shell half (Search Everywhere on double Shift, Go to file, symbol or
  action, Recent files, the tool windows, Run, Check, Publish) is heard by
  the page by physical key, so a Russian layout works. Find (Ctrl+F) and
  Replace (Ctrl+R) run in the active editor also when the focus is in the
  tree or a panel (`anywhere` in the keymap), never the browser's own.
  Search Everywhere
  (`ide/SearchPopup.tsx`) ranks files, workspace symbols from the language
  server and the keymap's actions; Find in Files (`ide/search.ts`) searches
  the package's texts with case, whole words and regex, Replace in Files
  edits open files through their editors so Ctrl+Z takes it back. The
  icons are JetBrains' New UI set, vendored (`ide/icons/`, Apache 2.0, see
  its `NOTICE.md`; `ide/icons.ts` picks one by file type and symbol kind,
  light or dark by the theme). The language client (`ide/lsp.ts`) speaks to
  the same door as the stdio clients — the header framing over WebSocket,
  the token as a subprotocol. The package's files are the services' file
  system (`ide/fs.ts`, a `file://` overlay): base files from the registry,
  drafts in IndexedDB per user, tenant, package and base version
  (`lib/pack-drafts.ts`, `ide/drafts.ts`; changed files are blue and new
  ones green in the tree and the tabs, «Discard changes» in the file's
  menu; the store is cleared on logout and when the signed-in user
  changes). On tab hide and on leaving the editor, the draft snapshot also
  includes changes still in Monaco's dirty models; it does not wait for the
  autosave timer. A remount at the same URI is a new session, even when both
  sessions open the same release. Dependencies are read-only and fetched when first opened (the
  Project window lists the exact versions from `PackRelease.closure`,
  omitting the package itself). The editor does not resolve the latest
  release when opening history: the LSP also reads this stored closure,
  even if the release or one of its dependencies has since been yanked.
  Concurrent file reads share the dependency fetch; after a failed read
  the next one retries. A response from a previous session is discarded. Every mount
  binds its session through `openPackage`; a check, a run or a publish
  refuses when the files under the editor are not the session's. The Run
  window runs every test, one file's or one test's (`packs:check` with
  `tests` selectors, each case with its duration; a failure shows the
  error and the backtrace, whose `file:line` places open the spot). The
  publish dialog (`ide/PublishDialog.tsx`) shows every changed file in a
  diff against the base or another chosen version, the version to publish
  as (next rc first, then existing rc versions, or a typed
  `X.Y.Z[-rc.N]`), and runs the publication's checks and tests at once;
  Publish waits for a clean check, sends `packs:publish` with
  `pack.star`'s version bumped, and the page navigates to the published
  version. The page (`PackEditorPage.tsx`) owns the session: files,
  drafts, the client, the registry's verbs; the page header is the app's
  (`PageHeader`): the package with its initials, the version badge with a
  switcher beside it, the area badge, a read-only badge (a shared package,
  `stroppy/*`, published through the admin door — the editor's files stay
  read-only, no banner), the description from `pack.star` (the latest
  release's, a neutral line when none); the actions are labeled buttons —
  what to run (all tests, a file, a case), Run, Check, Publish — with the
  keymap's shortcuts in their tooltips; Search Everywhere sits at the top of
  the tool stripe. The crumbs read tenant › Packages › package (back to
  the list, filtered to it) › version. States — loading, refused (the
  registry's cause), failed to start (the error, reload), language server
  disconnected (a banner with «Reconnect»). The editor's colours are VS
  Code's light or dark default with the kit's tokens (`ide/theme.ts`),
  VS Code's light or dark default with the kit's tokens (`ide/theme.ts`),
  following the application's theme as it changes.
  On the local stand: `make dev`, open `http://localhost:18347`, sign in;
  publish a package into your tenant (`stroppy-cloud pack publish
  packs/acme/s3-compat@v0 --server http://localhost:18347 --token stc_...
  --tenant <slug>`) and `stroppy/std@v0` into the shared area as the
  platform admin (the CI-token door above) — then Library → Packages →
  «Edit».
- **The door** (`GET /api/v1/t/{slug}/packs/lsp?owner=O&name=N&version=V`):
  a WebSocket carrying the protocol's header framing. The token never
  travels in the URL: a browser offers it as a subprotocol
  (`Sec-WebSocket-Protocol: stroppy.v1, bearer.<base64url(token)>`, the
  Kubernetes remote-console pattern; `internal/transport/wstoken`), the
  server verifies it before the upgrade and echoes only `stroppy.v1`; a
  non-browser client sends `Authorization: Bearer`. `?token=` is refused
  on both WebSocket doors (the live socket and this one), and the access
  log records the path only — never a query string or a header. Rules the
  door applies: a caller who is not a member of the tenant gets `403`
  before the upgrade; a package the tenant cannot see is `404`; every
  request on the session re-proves the token and the membership
  (`Options.Reauth`), so a revoked token ends the session at its next
  request. A browser's token lives ten minutes and the session lives as
  long as the editor: every 30 s the editor looks at its token and hands a
  fresh one to the session (`stroppy/renewSession {token}`,
  `Options.Renew`); the door takes it only from the same user and the same
  API token, a refused renewal ends the session. A dropped session is
  reconnected by the editor itself with a growing pause (0.5 s up to 10 s,
  jittered; `ide/reconnect.ts`), the status bar says «reconnecting»; only a
  session down for a whole minute shows the banner with Reconnect, and
  going back online or showing the tab again retries at once. Every request is detached from the read loop and runs under
  `lsp_request_timeout`: one past it is cancelled and answered with the LSP
  `ServerCancelled` error, a panicking one is answered with an internal
  error and logged with its stack — in both cases the session goes on.
  The documents live under `/packs/<owner>/<name>@vN/<version>/`, the
  package's and every dependency's alike (`lsp.Layout`; `pack lsp` on disk
  uses `<packs tree>/<owner>/<name>@vN/`); dependencies are read-only, a
  definition into `std` lands in std's file of the closure at its own
  version, and navigation goes on inside it. A field of a module struct
  (`stroppy.release`) jumps to what the field is bound to (std's
  `def release`). A dependency's file the editor opens stays the closure's:
  its text never becomes a package file. A foreign tenant's file is not a
  document of the session.
- **Stubs of the core primitives** (`pipelines/pack/lsp/abistub.go`). The
  primitives (`service`, `failure`, `input.int`, `ctx.container`) have no
  Starlark source; a jump to one opens a read-only stub of its module
  (`@stand.star`, `@provider/yandex.star`) rendered from the same ABI
  descriptors the core binds them by, the way an editor jumps to Python's
  `builtins.pyi`. Starlark has no syntax for types, so a stub is written
  like a `.pyi`, not as code: `def input.int(key: str, min: int | None =
  None, ...) -> input:` with a docstring of the text and each parameter;
  an object type is a `class` of its attributes, a field with its type
  (`image: str`), a method with its signature (`def first(self) ->
  machine: ...`), each with its text in a comment above. Nothing parses
  a stub: the renderer records the line of every name it writes
  (`Stub.Place`). A dot on a core object jumps to its attribute: the
  object's type comes from its constructor (`primary = service(...)`), a
  method's result (`db.first()`) or the parameter name the platform gives
  it (`ctx`, `st`, `env`, `i`). The web editor reads a stub under `/abi/`
  through `stroppy/stub {uri}`; `pack lsp` writes the stubs to
  `<user cache>/stroppy-cloud/abi-<N>/` and the editor opens them as files.

## The registry

- `POST /api/v1/t/{slug}/packs:publish` — the tenant door; the admin
  door `POST /api/v1/admin/packs:publish` is for `stroppy/*`. The
  request carries every file by path (base64). The server resolves the
  closure from the registry, evaluates the package, runs the checks and
  the `*_test.star` in the executor, and stores blobs (by sha256) and the
  release row only when everything passes. The answer carries
  diagnostics and test cases. A release stores the module, never the
  fixtures of its tests: a `testdata` tree at any depth is left out of the
  closure (`host.ModuleFiles`), while `pack test` reads it from the package
  directory. A closure document travels to a run as one result of an
  activity, and the engine refuses a payload past two MiB: the publication
  check `closure_too_large` refuses a closure over 1 MiB
  (`spec.MaxClosureBytes`) and names its size, and `pack test` names it
  too. The golden reports of `postgres-tpch`'s tests once made its closure
  33 MB, and no run of it started.
- `GET /api/v1/t/{slug}/packs`, `.../packs/{owner}/{name}`,
  `.../packs/{owner}/{name}/{version}` — what the tenant sees: the
  shared area and its own.
- `POST /api/v1/t/{slug}/packs:resolve` — the pinned closure by MVS
  (`{package: "owner/name@vN", deps: {...}}`); `deps` names a
  pre-release for a preset. A foreign name is not found.
- `POST /api/v1/t/{slug}/packs:check` — the publication checks and the
  tests over files as the editor holds them, storing nothing: every
  member's, whatever area the files name (the editor of a shared package
  runs its tests read-only). Publishing is the door the area rule guards.
- `POST .../packs/{owner}/{name}/{version}:yank` — new resolves skip it,
  pinned runs keep working.
- `GET /api/v1/t/{slug}/packs/closures/{sha256}` — a closure document
  by its digest: `owner/name@vN` → the exact version and files with their
  bytes. Every release carries the digest of its closure
  (`closure_sha256` on the release); a run pins its closure by it, and the
  interpreter fetches the document here with the run's token. The registry
  verifies the document before it leaves: its digest, then every file's
  hash and size. A release published before closures were digested keeps
  an empty digest and cannot run until it is republished.

Settings (`STROPPY_INFRA_PACKS_*`): `executor_pool` (2),
`executor_memory_mb` (2048: RLIMIT_DATA per worker, the collector's limit just under it; a worker that runs past it is killed and replaced, the package gets an `evaluation_failed`), `executor_timeout` (60s), `max_steps`
(50000000), `max_output_bytes` (8 MiB), `lsp_request_timeout` (90s: one
request of the web editor's language server past it is cancelled and answered
with an error, the session goes on; keep it above `executor_timeout`),
`victoria_logs_url` (empty: the VictoriaLogs the publication checks ask
about LogsQL; with none a publish refuses on every logs query and the
editor reports them unchecked), `logsql_timeout` (5s: one validation) and
the blob store `s3.*`:
`endpoint` (empty = AWS), `region` (us-east-1), `bucket`
(stroppy-packs), `prefix`, `path_style` (true), `access_key`,
`secret_key` (from the environment, never committed). The server creates
the bucket at start when it is missing (and waits for the store up to a
minute). The local stand (`make dev`) runs RustFS (S3-compatible;
MinIO's own image left Docker Hub) in the compose. Production needs an S3 bucket and credentials
provisioned by the user (`STROPPY_INFRA_PACKS_S3_BUCKET`,
`STROPPY_INFRA_PACKS_S3_ACCESS_KEY`, `STROPPY_INFRA_PACKS_S3_SECRET_KEY`,
and for an S3-compatible store `STROPPY_INFRA_PACKS_S3_ENDPOINT`).

Settings of a pack run (`STROPPY_INFRA_PACKS_RUN_*`): `run_timeout` (24h)
bounds a whole run and is its only time bound (a step has none);
`progress_interval` (5s) is how often the console reads a live step's
progress and how often a wait on a metric asks the store;
`max_records` (100000) caps the
measurement rows; `max_machines` (8) caps a stand; `metrics_url` (empty)
is the VictoriaMetrics or Prometheus HTTP API that answers the run's
metric conditions: `wait.until` and every window a metric opens (`at`)
ask it, and the console reads a live step's progress from it. With none
a metric condition fails the run
with the `metrics_unavailable` cause; a window a metric opens fails the
same way as its step opens, instead of asking an empty address until the
run's bound. The address is the store as the worker reaches it: on a
cluster the service's name. The run's own telemetry needs no setting: it
goes to the executor's local intake (below), which needs no address and no
token of its own. `token_grace` (1h) is how long the run's
registry token lives past the run's bound; `machines.*` are the defaults
every stand machine is ordered with (`image` ubuntu-2404-lts,
`instance_type` standard-v3, `disk_type` network-ssd, `zone`
ru-central1-d, `disk_classes` a list of `{class, type}`). `max_steps` is
the pack executor's own setting.

For a new YC machine, a disk with no `cls` uses `disk_type`. An explicit
`cls` uses `disk_classes`; without an entry only `ssd` is recognized, as
`network-ssd`. An unknown class or selected physical type stops the run
before allocation. Preview and provisioning use the same physical size:
round `gb` up to the catalog minimum and step (4 GiB for `network-ssd` and
`network-hdd`; 93 GiB for `network-ssd-nonreplicated` and `network-ssd-io-m3`).
A nonpositive, nonfinite or out-of-range request, or one that rounds past
256 TiB, is rejected. The package still reads the original `disk(...).gb`
budget, not the physical allocation.

After the new machine's agent connects, the platform prepares only its
new secondary disks with a `mount` path, before calibration or deploy.
It uses the attachment's device name, never a positional device path.
The script formats only a blank device, mounts it as ext4 and refuses
unexpected signatures. Raw disks and disks of brought or reused machines
are not prepared. A preparation failure stops the run before deploy.

Tables: `pack_packages`, `pack_releases` (manifest, tests, files by
hash, closure, `closure_sha256`, yank) and `run_results` (§12.2: one row
per run, measure and labels; the platform labels on every row).

## Machines

**Data disks.** A role's disk of class `ssd` is, on Yandex, a
nonreplicated SSD sized to its machine's write ceiling: a VM writes at most
100 MB/s per vCPU and 1 GB/s in all, a nonreplicated disk 82 MB/s per
93 GB block, so a machine takes as many blocks as reach its ceiling (2 vCPU
279 GB, 4 vCPU 465 GB, 8 vCPU 930 GB, 16 vCPU and more 1209 GB), shared by
its nonreplicated disks, and more when the data needs more
(`ceilingBlocks` in `pipelines/pack/bind/plan.go`). A small test's disk is
then as fast as a large one's on the same class, and engines are compared on
the machine rather than on how much they load. An installation maps a class
to another disk type with `infra.packs.run.machines.disk_classes`.

**Machines.** A package never chooses a machine: the same test runs on any
hardware the launch gives it. The launch binding (`bind.machines`, contract
`PackMachineOrder`) orders a machine for **every** role it does not place on
a stand: `{vcpu, ram_gb, platform?, disks?}` — the provider's family
(Yandex `standard-v3`, `highfreq-v3`; empty is the provider's default,
`host.Provider.Platform`) and the size of each disk by key. A role the
inputs count to no machines (no replicas) orders none. There is no
default: a role without one is refused (`pack_machine_not_given`), one with
no vCPU or RAM too (`pack_machine_invalid`), and a role given both a
machine and a stand (`pack_machine_and_stand`). A role on a stand runs on
the stand's machines, each what its facts say. `POST /runs:roles` answers
what a launch has to give on its inputs — the roles with their count,
generator mark and disks with their need (`bind.Declare`); the console's
machine editor is built on it. A matrix axis `{machine: true, values: [...]}`
gives every role a preset orders each machine in turn, keeping the
preset's disk sizes.

**Run bound.** The launch may bound its run (`run_timeout`, a Go
duration, in `PackRunInput` and `PresetWrite`); without one the run takes
the installation's `infra.packs.run.run_timeout`. A bound above
`infra.packs.run.run_timeout_max` is refused (`run_timeout_too_long`).
The registry token of the run lives as long as its bound plus the grace.
The ceiling is a week by default and never below the installation's
default bound: the server refuses to start otherwise.

The class ladder (`infra.packs.run.lineup`: a class's vCPU and index; the
design's default doubles from 2 to 128 vCPU, 100 index per vCPU) orders
nothing: calibration names a measured machine by the nearest step
(`hw_class`), the rating label.

**Calibration** (design §10.2, `infra.packs.run.calibration`): on every
machine, after provisioning and before the services, beside the image
pulls — the run is longer only when measuring takes more than pulling.
A container (`image`, `registry.stroppy.io/stroppy-io/calib:1` pinned by digest, built and
pushed to `registry.stroppy.io` with `make calib-image`; the default command
runs `deployments/calib/calib.sh`, and link probes override it with iperf3)
runs sysbench cpu on one thread and all threads, sysbench memory, fio
random 4k and sequential on the data disk (the boot disk when a role
declares none) and prints one JSON line per metric; `/proc/stat` is read
on the machine before and after for the **steal**. The links' bandwidth is
probed with iperf3 between the linked roles' first machines. The tools'
durations are configuration (`seconds.*`), as is `version`: numbers of
different versions are not compared.

The **index** is 100 × the all-threads score divided by `reference_vcpu`,
what one vCPU of the reference platform (Yandex `standard-v3`) scores with
every thread busy (`cpu_mt` over its vCPU) under this version — a busy vCPU
of the reference is worth 100, so a reference machine of n vCPU indexes
about 100n and lands on the ladder step of its ordered size. The
single-thread score is not the reference: with two threads per core it is
about twice a busy vCPU's (on prod `standard-v3`, 471 machines of version
1: `cpu_st` median 2333, `cpu_mt` per vCPU median 1178). `reference_vcpu`
is zero until it is set from such measurements
(`STROPPY_INFRA_PACKS_RUN_CALIBRATION_REFERENCE_VCPU`): until then the
measurements are recorded in the run result (`machines[].calib`) and the
index, the **effective class** (the ladder step the index reaches) and the
run's class stay empty. The **fingerprint** (`hardware` on the result)
groups the loaded machines (generators excluded) by processor model, vendor,
topology, vCPU, RAM as ordered (the kernel reports a little less, 31.34 of
32 GB, different by kilobytes between equal machines, so the next whole GB),
disk classes and platform, as the agents' facts
(`MachineFacts`, agent v0.2.5) report them; groups of equal size stand in
the order of their identity, so one stand reads one way. The result also
carries the same groups readable (`hardware_groups`: count, processor,
vCPU, GB, platform, disks), which the rating shows. **Noise**: while the test runs `/proc/stat` is read
every `interval_ms` on every machine; a steal p95 past `steal_threshold`
(5 %) marks the run `noisy` (`noise` on the result). A measurement that
fails is the platform's loss, logged: the machine reports no calibration
and the run goes on. A machine the stand already measured
(`calibs` in the run input, by machine name, of the run's version) is not
measured again — the stand's cache is 1.6's; the interpreter honours it.

## Parity with the old compiler

The v0.7.71 launch inventory is frozen in
[`packs/testdata/v07-pack-coverage.json`](../packs/testdata/v07-pack-coverage.json):
220 catalog combinations mapped to 262 distinct package tests, exported from
executing the old catalog and checked against its compatibility rules. A
combination the old catalog ran in several modes (TPC-H power, throughput,
full, their query-only variants, qualification) maps to a test per mode.
`go test -race ./packs` evaluates every mapped package, checks the exact test
set and loads each mapped test with its defaults, without importing the old
catalog or compiler. This proves coverage, not a successful real cloud run.

The old catalog and compiler are removed in 0.8. Before removal the
packages were stood against them; what each package reproduces and the
differences written down are recorded below, the coverage stays enforced by
the frozen inventory.

Each test of a package is checked against its own declarations: a package
with several tests shares its sources, so a refusal, a failure or a stand
field is read from the test that declares it, and the stands of the other
tests make their own objects reachable (`PackageStands` of `check.Input`).

The PostgreSQL engine pack (`packs/stroppy/postgres@v0`) reproduces the old
compiler's RunSpec for every catalog topology at every catalog version —
single, primary-replica, Patroni HA with etcd and HAProxy, PgBouncer in
front: the roles and their machine counts; the data volume of every
database machine (the workload's data times the role's share); the
containers — image, ports, mounts, files, environment keys, placement
(first, rest, all) — as a set, the old compiler's node-exporter left out
as the platform's own (it runs on every machine, "Windows of a run" above); the lines every configuration carries; the client
entry (scheme, login, port, database, options); every setting the old auto
tuning recorded for the primary, computed for the same machine; and the
huge pages asked of the primary's kernel. One difference is written down:
the old ladder started every data disk at the size
preset's floor; the new one sizes a nonreplicated disk to its machine's
write ceiling instead ("Machines" below), and the comparison reads the
volume the role asks for. The other engine tests
(MySQL and MariaDB, CockroachDB, YDB, Picodata, the Greenplum family,
pg-noop) reproduce their engine the same way, each at every catalog version.

The old topologies become presets of the engine's inputs (their names are
the old parameters' names); a role the old compiler named with a hyphen
(`db-replica`) is `db_replica` as a pack key.

`packs/stroppy/noop@v0` reproduces the plain noop of the old catalog (no
database, stroppy's own generator) for every script the old catalog gave the
noop protocol — tpcc/tx, tpcc/procs, tpcb/tx, tpcb/procs, tpch/tx, tpcds,
simple, execute_sql, baseline, banking and banking/inject — and for every
distinct noop RunSpec a live YC run accepted
(`pipelines/live/tests/noop/**/runs/*/input.json`). The stand is one
runner and nothing else. The old compiler handed stroppy a config file,
the package hands it the released CLI; what must agree: the script, the
driver (`noop`) and its URL (`noop://localhost`), the executor, duration
and VUs, the validation steps the noop driver skips (`std.validation_steps`:
validate_population, validate_answers, verify), and every workload parameter the
package names. Two differences are written down, not asserted equal: the
package leaves the schema defaults the old compiler baked to stroppy's
own, and a stroppy release is the package's decision (the old catalog
pinned 6.5.0, `stroppy/std` runs 6.7.1). The old run
fields — `query_timeout`, `log_level`, `seed`, the step filters — are
fields of a run (`runs.star`). The noop package is
not pg-noop: that one is a PostgreSQL-protocol server with the io_uring
ceiling, a different database and a different measurement.

`packs/stroppy/external@v0` reproduces the external database of the old
catalog (nothing deployed, the runner measures through the protocol's
exporter) for the five protocols of the old
compiler's own test, each with the scripts the old catalog gave it
(eleven on PostgreSQL, procedures, TPC-DS, banking and its fault injection
included; eight on Picodata and YDB; eight on CockroachDB, without TPC-DS
and banking), and for every distinct external RunSpec a live YC run accepted
(`pipelines/live/tests/external/**`). A DSN speaks one protocol, so the
driver is fixed with the test: the package exports one test per script
and protocol (`simple_pg`, `tpcc_mysql`, …), each with a single-option
`protocol` input and a secret `dsn` input. What must agree: one runner
machine and nothing else; for PostgreSQL and MySQL the exporter the old
compiler placed on the runner — image, port, scrape, restart, environment
and command with every collector — and no service for the other protocols;
the driver and the URL, which is the DSN verbatim; the schedule and the
workload parameters as for noop. No assertion prints a DSN: the examples
are invented logins, the recorded ones are read at run time. On the
picodata protocol TPC-DS is its load alone (`--no-steps
validate_answers,workload`), as the old catalog's rule
`tpcds-picodata-load-only` limited it; banking is one invocation there, as
the old run was.

`packs/stroppy/custom@v0` reproduces the custom image of the old catalog
(the tenant's Docker image on the db machines): the catalog's own example,
the official postgres image, for every protocol with the scripts the old
catalog gave it (as for the external database), and the shape of the old
compiler's own test (two machines,
the image's endpoint scraped on a metrics port). As with external, the
driver is fixed with the test (one test per script and protocol). The
inputs keep the old form's names (`image`, `port`, `user`, `password` —
secret, `database`, `url`, `nodes`, `data_dir`, `healthcheck`,
`metrics_port` — 0 when the image has no endpoint — `metrics_path`); the
environment and the command are JSON text, since the form has no
structured inputs. What must agree: as many db machines as `nodes` and one
runner; the image's container on every db machine — image, port,
environment, command, data directory on the data disk, restart — and the
exporter of a PostgreSQL or MySQL image next to it, after it, logged in
with the tenant's user; the client entry, where the old `${ip:role:db}`
is read as the role's first machine; the schedule and the workload
parameters as for noop. Two differences are written down, not asserted
equal: the old Docker healthcheck ran a shell command with an interval and
retries, the package waits for the same words as a readiness argv; and the
old schema refused a YDB protocol whose database is not a path, where the
package leaves that to stroppy's connection error.

## Workload packages: TPC-B, TPC-H, TPC-DS

`packs/stroppy/postgres-{tpcb,tpch,tpcds}@v0` run TPC-B, TPC-H and TPC-DS
on every engine the catalog gave them: a test per script and engine
(`tpcb_mysql`, `tpch_picodata`, `tpcds_greenplum`, …) and, on PostgreSQL,
OrioleDB, MySQL, MariaDB, CockroachDB and the Greenplum family, per named
mode of TPC-H and per TPC-DS mode (`tpcb`, `tpcb_orioledb`, `tpch_power`,
`tpch_full_greenplum`, `tpcds_benchmark_mariadb`, …), built on the engine's
stand through `std.benchmark(...)`. YDB and Picodata take the TPC-H legacy
pass only: they have no generated query streams. The Greenplum family runs
the refresh functions since stroppy 6.7, which keeps orders and lineitem as
heap tables there. On the picodata protocol TPC-DS is its load alone
(`tpcds_picodata`). TPC-H on Picodata starts from scale factor 0.1 and one
virtual user: under auto tuning its motion rows are the rows of lineitem at
the scale factor, and the small machine holds them for at most four queries
at that scale (`vus` 1–4 there). The inputs keep the old
form's names (`branches` is TPC-B's scale factor; `scale_factor`,
`streams`). The flags are those of the released stroppy CLI std pins
(6.7.1), read from its `probe -o json` (`packs/testdata/stroppy-probe.json`);
the packages' `testdata` holds real reports of stroppy 6.6.0 against a local
PostgreSQL, and the parity
test replays them.

- **TPC-B** loads the branches and runs `tpcb/tx` or `tpcb/procs` for a
  duration; the load before the workload step is a step of its own, the
  headline is the transaction rate.
- **TPC-H**: the legacy pass (answers validated, then the workload step for
  a duration); the named modes of stroppy 6.6 — `power`, `throughput`,
  `full` — own their schedule and take no duration or VUs; `streams` 0
  means the TPC-H minimum for the scale factor (the old form's table). The
  full schedule records `qphh` only when stroppy's `tpch.benchmark` report
  says `eligible` and carries `qphh_at_size`; power and throughput never
  do — they lead with the query time and the phase time instead. A scale
  factor below 1 is nonstandard to stroppy: the score stays withheld.
- **TPC-DS**: the legacy pass, the `queries` mode (one pass of the query
  streams for a duration), and the `benchmark` sequence (load, power, two
  throughput and two maintenance tests), which needs an even number of
  streams, four at the least — refused by the package before anything is
  bound, as stroppy refuses it at define time. `qphds` comes only from
  `tpcds.benchmark`.
- `query_geomean_ms` and `query_total_seconds` are recorded for a complete,
  clean single-worker pass of a query set (22 TPC-H statements, 103
  TPC-DS), the old headline's single-stream rule,
  computed from the report's per-query histograms in Starlark.
- `std.benchmark` grew for these: `headline`, `query_set`, `measure_from`
  (the load is a step; the measurement opens when the workload step
  starts), `extra` (measures read from the report's workload reports),
  `can_start` and `refusals`.

Each test reproduced the old compiler's RunSpec (same machines, containers, files, client
entry and auto tuning — the analytic profile for TPC-H and TPC-DS); the package's argv was read
as the stroppy config the old pipeline wrote (an absent
flag is stroppy's documented default; what the old form baked and the
package leaves to stroppy is written down per case: the stream count of a
named TPC-H mode), and what the run records was checked against the old result's
headline of the same report — scores and the query pass present when the
report has them and absent when it does not — for PostgreSQL and OrioleDB;
the next section's harness covers the other engines. One rule
of the PostgreSQL settings came out of this: `server_settings` counts the
analytic `work_mem` from the `shared_buffers` the engine declares in its
own settings (OrioleDB's 256 MB) and only falls back to its quarter of RAM
when the engine names none.

## Workload packages: the remaining old scripts

`packs/stroppy/{postgres-tpcc,tpcc-procs,simple,execute-sql,baseline,banking}@v0`
run the other old scripts on every engine the catalog gave them, one test per
engine (`tpcc_mysql`, `tpcc_procs_mariadb`, `simple_ydb`, …), on
`std.benchmark` with the load as a step and the measurement from the
workload step. Their `testdata` holds real stroppy 6.6.0 reports;
they were replayed through the old compiler for each engine — with the TPC
packages' tests on the engines the section above did not cover.

| Package | Engines | Inputs (the old names) | Headline | Notes |
|---|---|---|---|---|
| `postgres-tpcc` (`tpcc_<engine>`) | OrioleDB, MySQL, MariaDB, CockroachDB, YDB, Picodata | `warehouses`, from 1 | `tpmc` from `tpcc.compliance` | beside the PostgreSQL flagship `tpcc` |
| `tpcc-procs` | PostgreSQL, OrioleDB, MySQL, MariaDB, CockroachDB | `warehouses` | `tpmc` from `tpcc.compliance` | |
| `simple` | PostgreSQL, OrioleDB, MySQL, MariaDB, CockroachDB, YDB, Picodata, the Greenplum family | — | `qps` | |
| `execute-sql` | the same eight | `sql_body` | `qps` | the body's `--= name` sections are the queries; a body without one is refused before binding, as stroppy refuses it at define time |
| `baseline` | the seven without the family: the catalog refuses it there | `rows`, `load_workers` | `tps` | |
| `banking` | PostgreSQL, OrioleDB, MySQL, MariaDB, YDB, Picodata | `accounts` | `tps` | the measurement is the `transfer` step |

What the catalog refused is not a package test: procedures on YDB,
Picodata and the Greenplum family; `baseline` on the family; `banking` on
CockroachDB, which has no ROLLUP; `banking/inject` on the PostgreSQL and
OrioleDB images the platform deploys, which ship without the Macavity
extension. `banking/inject` runs where the old catalog let it — on pg-noop
and noop and, over the pg protocol, on an external database or a custom
image that has the extension: `std` declares its four inputs
(`inject_inputs`: `inject_point`, `inject_action`, `inject_every`,
`inject_occurrence`) and `inject_parameters`, the stroppy flags of the fault.

An engine may carry `dialects` — a dict of script to SQL dialect, or a
function of the inputs that returns one — and `std.benchmark` passes it as
`--sql-dialect` when the workload names none, as the old compiler wrote the
same parameters: the Greenplum family asks `gp` of TPC-H and TPC-DS, MariaDB
its own dialect of TPC-DS, CockroachDB 24.1 `crdb24` of TPC-C.

The packages for CockroachDB and YDB take stock tuning only (their refusal
of auto tuning is the harness's own case), so the old form is compiled with
stock tuning for them; Picodata and the Greenplum family are compared at
stock tuning in this harness, and under auto tuning by their engine tests.
The Greenplum family is compared on the old compiler's hardware: class
labels in the old presets and the lineup are not shapes. A script without a
built-in population has no data volume: the package gives its disk the
one-gigabyte floor, and only the roles and machines are compared; YDB's
storage disks follow its pdisk rule (`sameYDBDisks`).

`std.benchmark` hands an engine the workload as a struct — `script`,
`data_gb`, `raw_data_gb`, `vus`, `load_workers`, `analytics`, `runner`. Its `scheduled = True`
declares a workload that owns its schedule (a named TPC-H mode, the TPC-DS
benchmark): its runs have no executor, virtual users, duration or step
filters, stroppy fixes them, and `workers(i)` sizes the stand where the
number does not follow the runs. `vus_default` and `vus_max` bound a run's
virtual users where an engine needs its own.

An engine declares what the form and the refusal check read beside its
stand:

- `rules`: form rules over the launch (`rule(expr, id)`, merged into every
  test of the engine); their words are `rules.<id>` in the engine's
  locales. This is how PostgreSQL's topology (`sync_le_replicas`,
  `patroni_needs_replica`), MySQL's and MariaDB's replication shapes,
  CockroachDB's odd node count and localities, YDB's storage shapes and
  Picodata's tiers are refused while the form is still open. A rule reads
  the launch as it came: a field without a default is absent until it is
  set (`'key' in root` first), and so is a field of a freshly added row.
- `can_start(i, st, facts)` with `refusals`: the engine's refusal on the
  bound stand, run before anything is created; `facts` carries the
  workload's `script`, `raw_data_gb` and `vus`. `refuse(refusal, …)` names a
  declared refusal with its parameters, and its words are
  `refusals.<key>` in the locales. The parameters a launch sees are numbers
  and booleans: a string is left out of the answer, so a word names a tier
  by its replication factor, not by its name.
- `broken`: the scripts stroppy cannot run on the engine yet, each with the
  number of the stroppy issue that tracks it (`{"banking": 311}`); a test of
  such a script is refused before the queue with `stroppy_issue`
  (`stroppy/std` `workload.star`), and the entry goes when stroppy fixes it.
- `client_tls`, `client_options`, `probe_sql`, `kept_steps`, `dialects` and
  `managed_ydb`, as the sections below describe them.

`std/haproxy.star`'s `IDLE_TIMEOUT_S` is the inactivity timeout of a proxy
in front of the database: the longest HAProxy takes (24 days, its timers are
32-bit milliseconds), since a long analytic query is silent on its
connection for as long as it runs and a proxy must never cut it. Every
engine's proxy uses it.


`std.benchmark` passes an engine's `managed_ydb` — the key of a managed YDB
database the engine binds — into the stroppy container call
(`ctx.container`/`ctx.start`, `managed_ydb=`), so stroppy runs with the
provider's IAM credentials for it; an engine without the attribute passes
nothing.

## pg-noop

`packs/stroppy/pg-noop@v0` is the PostgreSQL-protocol blackhole of the old
catalog (`catalog.PgNoop`): one container of the official image, by digest
(`0.2.0` the default, `0.1.2`), on a `db` machine with no disk — a
protocol-only server stores nothing. The server is told only what the old
compiler told it: `PGNOOP_HOST=0.0.0.0`, `PGNOOP_PORT`, and `PGNOOP_WORKERS`
when `workers` is not 0 (0 is one per CPU, the server's own sizing); its
readiness is the old healthcheck's command (`nc -z 127.0.0.1 <port>`) as an
argv. The client entry is any login with the PostgreSQL user and database.
The package runs every script the catalog gave the pg protocol — TPC-C,
TPC-B, TPC-H, TPC-DS, simple, execute_sql, baseline, banking — with the
same report reading as on a database (tpmC from the compliance report, the
query pass for TPC-H and TPC-DS), and refuses TPC-C and simple on build
0.1.2, which cannot answer them. `latency_ms` and `error_rate` of the old
form are not offered: the old compiler refused them on 0.1.2 and dropped
them on 0.2.0 — they never reached the server.

The package requests `seccomp=unconfined` and `memlock=-1` as the old
compiler did for io_uring. It runs only on a disposable machine; the
kernel still determines whether io_uring can start. The parity replays the recorded pg-noop RunSpecs
of the live matrix (build 0.1.2, execute_sql) and the real 6.6.0 reports of
each script; the package's own tests cover the stand, the login and the
0.1.2 refusal.

## LakeHouse over S3

Five packages compare S3-compatible storages under TPC-DS on Iceberg.

- `stroppy/s3` is the shape every storage shares: four `storage` nodes
  (the machine the launch orders; the campaign uses 16 vCPU and 64 GB), each
  with four `nonreplicated` disks `/data1`..`/data4` (at least one 93 GB
  step; the launch sizes them, and Garage, Ceph and S3R read the size from
  `m.disk("dN").gb`), a bucket
  `warehouse` and fixed stand credentials. Clients never call one node: the
  stand puts an HAProxy on `127.0.0.1:9000` of every client machine over all
  four nodes. A storage package gives `deploy`, a health path and how it
  survives the loss of one node. The balancer checks a node with an
  HTTP/1.1 GET that carries a Host header (`tcp_config` of `stroppy/std`):
  MinIO answers 400 to an HTTP/1.0 request without one, and every node
  looked down.
- `stroppy/minio` runs our MinIO build (`make minio-image`): every node
  lists all sixteen drives by address, one erasure set, `EC:4` (12 data,
  4 parity).
- `stroppy/garage` runs Garage v2.6.0 with three copies of every object,
  each node its own zone, so the copies sit on three different nodes; every
  data disk is a data directory with its capacity. A job forms the cluster
  through the admin API (connect, layout, the stand's key) and waits until
  every partition has quorum; the balancers check `/health` on the admin
  port. The stand's key has Garage's form (`GK` and 24 hex digits), which
  every other storage accepts too.
- `stroppy/seaweedfs` runs `weed server` 4.57 on every node: masters on
  the first three (Raft takes only an odd number), a volume server over the
  four disks, a filer with its own LevelDB that follows the other filers,
  and an S3 gateway. Replication `001` keeps two copies of every volume on
  different nodes. weed runs as the container's root: the image hands
  `/data` to its own user only when `/data` itself is foreign, and the disks
  are mounted below it.
- `stroppy/ceph` runs Ceph v21.2.0 without cephadm: one container per node
  runs a script that writes `ceph.conf` and keyrings from the stand's
  constants and starts a monitor on the first three nodes, the manager on
  the first, an OSD per disk on a BlueStore file (`/dataN/osd`, a twentieth
  of the disk left to the filesystem) and a RADOS gateway. The first node
  creates the data pool erasure-coded 2+2 with host as the failure domain
  (`bulk`, so its placement groups exist before the load) and the stand's
  S3 user; the other RGW pools keep three copies on different hosts. Every
  step is skipped when its state is on disk, so a restarted container
  rejoins the same cluster.
- `stroppy/s3r` runs Picodata S3R 2.3.0 from our copy of the vendor's image
  (`registry.stroppy.io/stroppy-io/s3r`): the four nodes are the four
  instances of one replicaset (`replication_factor: 4`, every instance a
  voter and its own failure domain), each disk a failure subdomain `hba=dN`
  under its node, objects erasure-coded 2+2 over the sixteen disks. The
  first node runs `init.sql` through the image's entrypoint once all four
  are online (`S3R_INIT_ENABLED`, `S3R_INIT_EXPECT_INSTANCES`); it maps the
  stand's key to the Picodata admin. S3R preallocates a disk's capacity at
  formatting, so a disk takes nine tenths of its filesystem. Extents are
  1 GiB, as the vendor recommends: a disk with room for four extents never
  formed its first group (`position_full`), one with room for sixteen did. The image runs as
  UID 999 and needs `seccomp=unconfined` for `io_uring_setup`; the disk
  directories are handed to it with `host.dir`. Balancers check
  `/-/ready` on the S3 port.
- `stroppy/lakehouse` is the query side on three `engine` nodes (the
  campaign orders 16 vCPU and 128 GB): Lakekeeper with its Postgres on the first node and Trino 484 on
  all three, the coordinator working too. stroppy passes its warehouse both
  as the catalog warehouse and as the data location and accepts only
  `s3://bucket/prefix`, so the Lakekeeper warehouse is named
  `s3://warehouse/lakehouse`; its storage profile has remote signing and STS
  off, since stroppy's Iceberg client signs its own requests. Containers
  share the machine's network, so Lakekeeper's metrics move to 9184: its
  default, 9000, is the storage balancer's port, and 9100 the platform's
  node exporter's. Apache Ranger 2.9.0 runs
  on the first engine node over the catalog's Postgres. The image's own
  setup runs with the stand's `install.properties` (no audit store) and a
  script that creates the service `stroppy_trino`, whose default policies
  give the user stroppy connects as every access. Trino uses
  `access-control.name=ranger`. Its plugin downloads the policies with basic
  auth, because Ranger refuses unauthenticated downloads by default, and
  does not audit. Trino starts only after Ranger has the service.
- `stroppy/lakehouse-tpcds` loads the 24 tables with `tpcds/s3` from an `xl`
  generator, then runs `tpcds --benchmark=true` on Trino: power, two
  throughput phases with an even number of streams (at least 4) and two
  maintenance phases. The load is a separate run, so stroppy withholds
  QphDS@SF; the measures are the phase durations, rows and bytes written,
  and the rating ranks the power phase among runs of the same scale,
  streams, catalog and engine on the same hardware class.

## Picodata: instances in slots, tiers, per-core

`packs/stroppy/picodata@v0` is the Picodata engine of the old catalog
(`catalog.Picodata`): the instances of the launch's tiers are dealt out
over the machines round-robin, as the old compiler dealt them — instance
*n* on machine *n* mod machines in slot *n* div machines — and every
instance is a service of its own (`picodata`, then `picodata_2`,
`picodata_3`, …) placed with `db.at(machine)`: its ports (3301/4327/8081
plus the slot), its data directory (`data/picodata/<slot>`), its
configuration (instance name `<machine>-<slot>`, `failure_domain.host`,
peers one per machine on iproto 3301) and its own readiness check. The
directories are `host.dir` under the platform's data mount,
`/data/stroppy/picodata/<slot>`, mode 0750, owner 1000:1000; a brought
machine owns no platform data volume, and the platform refuses the mount
there — the package does not bypass that.

- **Instances per machine**: the launch's `instances_per_machine`, or under
  auto tuning the vCPUs of the machine the launch gives (`env.machine("db")`;
  unknown, one instance); the old form's
  `tiers` rule still holds — a tier's instances divide into replica sets of
  its `replication_factor`, which needs as many machines as instances per
  machine give.
- **Tiers**: a typed list (`input.list("tiers", item = input.object(…))`) of
  tier rows (`name`, `instances`, `replication_factor`, `can_vote`,
  `bucket_count`, `replication_mode`, `wal_mode`); empty means one tier
  `default` over `nodes` machines with `replication_factor`. The form
  refuses a wrong shape while it is open: a duplicate or missing `default`
  name (`tier_default_named`, `tiers_unique_names`), instances that do not
  divide into replica sets (`tier_whole_replica_sets`), no voting tier
  (`tier_voter`), and `sync`/`fsync` on a build before 26.2
  (`tier_replication_mode_since_26_2`, `tier_wal_mode_since_26_2`). On 26.2
  the configuration names `replication_mode` and `wal_mode` (the launch's
  or the defaults `async`/`write`), as the old configuration did.
- **Auto tuning** (`tuning = "auto"`): memtx per machine — RAM less the OS
  reserve, split over the instances, less 256 MB of system arena and a
  15 % headroom, in 256 MB steps — and the init sidecar's statements:
  `sql_runtime_concurrency_max` from the load over the endpoints,
  `sql_storage_cache_count_max = 200`, `sql_storage_cache_size_max = 32 MiB`,
  `sql_motion_row_max`: 50000 × instances for the OLTP workloads. TPC-H
  takes the rows of lineitem at its scale factor (`facts.raw_data_gb`) with
  a 10 % headroom.
- The engine's `can_start` refuses the launch before anything is bound, in
  words: `motion_rows_too_many` when a machine's memory
  (`env.machine("db").ram_gb`) cannot hold TPC-H's rows on the move for the
  concurrent queries (the old compiler's `picodata_scale_exceeds_memory`),
  `tier_needs_machines` when a tier's replication factor exceeds the
  machines its instances fill, and `memtx_too_small` when the workload's
  data with tuple overhead exceeds the arenas of the default tier (the old
  form's `picodata_data_exceeds_memtx`). The launch's `memtx_memory_mb`
  stands as given; under auto tuning the arena is the bound machine's.

`parity_picodata_test.go` stands the package where the old compiler's
RunSpec stood for 26.1 and 26.2, stock and auto, four instances on one
machine and twelve on three (replication factor 3, HAProxy), explicit and
per-core, and for TPC-H at SF 0.1 with one query (the motion rows under
auto tuning); the stock parity covers every series, 25.3 included. It
compares every instance's image, ports, environment, restart, readiness,
mount and configuration (tier, name, peers, addresses, memtx), the
directories with their owner, the init sidecar's statements, order and
mount, and HAProxy's servers in the deal order. The local
`TestLocalPicodataSlotPackageConfig` runs a second slot's configuration on
the cached official image 26.1.3 alone, without a network, and waits for
Online.

## Stands

A **stand** (design §9) is a tenant's named set of machines in Graphene:
the `agent` records under `stand/<name>`, with the service containers
beneath them. Graphene owns what it holds; the server's row owns the
lease, the dirt and the origin. Stands come three ways: a run's **keep**
(`Keep` on the run hands its records to a named stand — the server
creates the stand row and the Graphene record for it), **machines added
over ssh** (`POST .../stands/{id}/machines`: a run installs the agent on
each and hands it to the stand), and **«Развернуть стенд»**
(`POST .../stands/{id}:deploy`: a run deploys a test's stand without
running the test). Every stand operation is a `stroppy-pack-run` run whose
input carries a `stand` operation instead of — or beside — a test. It is
queued as an ordinary run of the tenant (`run.Service.LaunchStandEnroll`,
`LaunchStandDeploy`): it waits for the stand's lease, holds it while it
runs and frees it when it ends; its status, events and logs are a run's,
and `Run.stand_op` (`stand`, `kind`: `enroll` | `deploy`, `machines`) names
the operation. An enrollment pins no test and orders nothing from a
provider, so it names no provider profile and takes no quota; its
timeline (`GET .../runs/{id}/timeline`) is the platform's phases and
failure alone. Every
Graphene call of the stands service is made in the tenant's namespace,
where the tenant's runs find the stand.

**Binding** (`bind` in the run input, §9): `db: {stand: perf-lab,
machines: [pg-1]}` or `select: {tier: db}` — the first `count` machines
whose labels match; one stand machine may serve several roles; a bound
machine is what its facts say, and the stand reads them.
The server reads the stand's machines from Graphene into the run's input
(`stands`); the interpreter **attaches** to their agents instead of
declaring machines, and the run's `st` carries the stand's addresses.
A binding to a stand the run does not bring, or to a machine the stand
does not have, is the `stand_not_bound` refusal. **`reuse: true`**: the
services the stand keeps on a machine are compared with the
declaration — the same key, image and ports attach to the kept container
(`docker.attach`), a difference is the `spec_mismatch` refusal with the
diff. Every service container carries its image as a label
(`stroppy-image`), so the comparison reads the tree alone.

**Source positions.** Activities dispatched by Starlark commands, jobs,
file operations and network probes carry the original call location in the
worker span via Pipeline SDK. A retry keeps that location. Container ensure,
provider setup and background metric reads do not inherit it. Cloud accepts
only a relative `file:line:column`; it does not infer a location from timing.
The integration test runs a real `ctx.command` through a local Temporal server:
`(cd pipelines && go test -race -tags integration ./internal/packrun -run '^TestStarlarkCommandSourceOnTemporal$')`,
with `TEMPORAL_CLI` set to an installed Temporal CLI.

**Dirtiness.** `ctx.command` and a `job` with an arbitrary command on a
brought machine make the stand dirty: the run's result lists them
(`dirty`: machine, step, command) and the server marks the stand when the
run ends (`stands.Service.Finished`). `service`, `host.*` and `files`
are records with rollback and do not dirty it. A leased stand refuses
another run (`ErrLeased`); `:release` ends the lease, and with `forget`
the dirt. The stand keeps its machines' measurements (`stand_calibs`):
a run on the stand does not measure what the stand already knows.

**Writes are a member's.** Every stand mutation — create, patch,
release, delete, ssh machines, deploy — requires the tenant's write
permission (`tenant.Role.AtLeast(RoleMember)`): a viewer, a person's or a
run's scoped token, reads and changes nothing. `TestViewerCannotChangeStands`
proves no Graphene or database write happens for either. A stand is never renamed — Graphene's stand id is its
name — the door refuses with `stand_rename_refused`; labels change freely.

## Package measurements

`ctx.record` supplies explicit values. On success, collect additionally
queries declared measure aggregates over the closed step's time window.
An `alert` waits for the worst reported value to break its threshold, in
one activity that asks the store itself. A threshold must remain violated
for its `hold` window; missing samples reset the window. A warning appears
in the timeline, and `level="fail"` stops the workload with the alert key.
Every MetricsQL selector is restricted to the current run before the
query is evaluated, including selectors inside aggregations. An absent
series produces no row, not zero. The server writes recorded results and
pinned unit and direction to PostgreSQL before finalizing the run. Replays
upsert the same `(run, measure, labels)` and do not overwrite a newer value.

The Results tab renders package-declared widgets. The Metrics tab instead
lists telemetry observed for the run (`metrics:names`) and draws selected
series (`metrics:series`), with an advanced PromQL query scoped to the run.
It does not use a database-specific metric catalog.

## Package ratings

A rank declaration of a test (`rank(key, measure, aggregate, compare_by,
partition)`) says what makes the runs of a package comparable, and the
rating reads nothing else. `GET /api/v1/t/{slug}/packs/rating?owner=&name=`
ranks versions of one package line over the tenant's completed runs.
`rating.tenant` (the tenant setting) is on by default and is what a matrix launch starts with; `GET /api/v1/public/packs/rating?name=` ranks a
system line (`stroppy/<name>`) over the completed runs every tenant
published with `rating.global`, and answers 404 `public_rating_not_found`
while the public rating is off; `GET /api/v1/public/packs/rated?period=`
lists the system lines with such runs in the period (name and run count),
which is what the public leaderboard offers to pick from, and
`GET /api/v1/public/packs/texts?name=&version=` gives the words of a ranked
system release by language. Both narrow by `test`, `rank`, `period`
(30 days by default), `origin` (`provisioned` | `brought`), `cursor` and
`limit`. Every entry carries `machines`: the loaded machines of the run
holding the value, read from its result (`hardware_groups`), so a reader
sees the processor, vCPU, GB and platform behind the number. A public entry
also carries `share_token`, the run's public report (`/s/<token>`): the
run's own rating link (`shares.for_rating`, one per run), a metrics share
the server makes on the author's behalf the first time, since publishing
to the global rating is consent to show the numbers. The author's own
links are never handed out: they were made for chosen readers, perhaps
with configs. A rating link the author revoked or let expire is not
replaced, and the entry then has no link.

The declarations come from the pinned manifests. Every version of the line
that recorded rows in the window is read as a release under the viewer's
area rule — a version the viewer cannot see is skipped — and versions that
declare a rank identically are read as one. A result competes in one table:
the same recorded row labels (the measure's `by`), the same `compare_by`
values and the same `partition` values. An input of `compare_by` takes the
value the launch stored or the input's declared default (an empty string
when neither exists); a platform label takes the row's `class`
(`hw_class`), `hardware` (`hw_fingerprint`), `origin` or `provider`. The
entry's `value` is the rank's aggregate over the table's runs in the window
— the best by the measure's direction (the later recording wins a tie), the
median (interpolated as `percentile_cont`) or the latest run's value — with
the median, the run count and the run that holds the value beside it.
Places count inside the table, so the versions of the line compete with
each other. Brought hardware is ranked with the rest and marked by its
`origin`; `origin=provisioned` hides it. The partial results of a failed or
canceled run never rank, and neither does a run nobody opted in. A package
launch starts with both rating flags off; `PATCH /runs/{id}` with `rating`
opts a run in. `TestIntegrationPackRating` covers both ratings end to end.

A workload of `stroppy/std` (`benchmark(...)`) declares one rank, `best`:
the lead measure's best, partitioned by the machines' effective class, and
compared by the inputs that name the engine's stand — every input its
`subject` reads (`stand_inputs`: version, replicas, replication, nodes,
proxies) — then the workload's scale. PostgreSQL 16 and 17, or one node
against three, never share a table. `packs/ranks_test.go` holds the inputs
of each engine.

## Saved package runs

A tenant preset stores a test address, inputs and a binding. An address on a
major line (`owner/name@v0/key`) selects the latest visible stable release
when the preset is checked or launched. An exact version can name a
pre-release. A launch pins the release and closure; a keyed retry returns
the original run even if someone edited the preset.

A matrix crosses its ordered preset list with its input axes. Each axis
replaces one declared test input; there are no per-cell overrides. Preview
checks each cell against admission without opening a run. A CPU shortfall
on a borrowed machine is a warning, not a refusal. The console sums planned
step time only when every cell has an estimate. This is not a finish-time
forecast: the ordinary run queue and quotas determine when cells start.

A manual launch accepts one `keep` duration (default: no retention) and
one `rating_tenant` switch (default: the tenant setting) for all cells. It
never publishes them globally. Launch stores resolved requests and options
and submits the cells to the ordinary run queue, without a matrix-specific
concurrency cap. The same launch key resumes the stored submission; cell
retries reuse its options. `/runs` can filter by `preset_id` and
`matrix_run_id`. A schedule targets a preset or a matrix; its overrides
are a name, a provider profile and stand retention. Its history points to
the run or matrix submission that was created. The scheduler reads only
these two target types; stored schedules with other target types are not
fired or rewritten.

A matrix launch can be stopped (`POST /matrix-runs/{id}:cancel`: every run
of its cells that is still going is asked to stop) and its failures
launched again (`POST /matrix-runs/{id}:retry-failed`): inside the same
submission, each cell that made no run or whose run failed or was stopped
gets a new run, and the cell names that run from then on; a cell whose run
went well is left alone. The retry takes an `Idempotency-Key`: the same key
replays the same retry. `POST /matrix-runs/{id}:share` freezes the submitted
cells as a public matrix report: preset names, test pins, statuses and refusal
codes. With metric scope it also includes recorded scalar measures. It never
includes launch inputs, bindings or credentials. Changing a matrix or retrying
its cells does not change an existing publication. `GET /matrix-runs/{id}/summary`
compares completed cells with those of the preceding launch of the same matrix.
It matches on the preset and frozen request, not the row order; each matched
cell carries the two run IDs and the same verdict counts as run comparison. `GET /presets/{id}:describe` is the test a preset
names at the moment — a major line moves with the package's stable releases
— with its closure and manifest; the console reads the kinds of the inputs
from it to read the values of an axis as the test would.

The run's `results`, `timeline` and `pages` endpoints read the pinned
published test, not the current release. The timeline shows observed
step windows while the run is live, then uses the interpreter's final
or partial result. Results omit values the interpreter never recorded.
A package rerun uses the original exact test, inputs and binding. It goes
through admission again; it cannot resume a legacy workload segment or
create a legacy test from a package run.

`Run.pack_spec` exposes the saved inputs without secrets and the stand plan
captured at admission. It shows bindings to existing stands and the keys of
external resources, but no external endpoint or credential. `RunOverview`
reports observed machines and containers from run events, with each role as
the key declared in the test. It does not report planned machines as facts.
For a finished run without a kept stand, an earlier online observation is
shown as stale, not as proof that the machine is still online.

A file the test saves with `ctx.save` is an artifact of the run that outlives
it: the interpreter hands every saved file to the stand for
`spec.ArtifactRetention` (30 days, the legacy pipeline's log retention — one
constant for both), after the upload is verified; a failed upload is a
warning, not a failed run, and a canceled run keeps nothing. Content given to
`ctx.save` travels as one payload: past two mebibytes as it travels (bytes
as base64) `ctx.save` fails the run with `too_large` before sending. A file
of a machine does not travel through the run at all: `ctx.save(f, m =
machine, path = ...)` makes the machine upload it as it is, whatever its
size, and the run learns only its sha256 and size. The run's
`files` in its result name each artifact, so `GET /runs/{id}/artifacts`
lists them and `GET …/artifacts/{id}` downloads the bytes, on a successful
and on a failed run alike. The record is the run's own: `<run id>-file-<key>`
(`spec.ArtifactName`), with `-<the run's name>` after the key when the step
ran several times. Graphene knows a record by its name alone in the
namespace, and a name without the run made every run of a pipeline declare
one record: the next attached to the one before it and lost its report. The
file sources (`f.at`) and `file_link` read
the same record: `PackSources` accepts a record the run owns or one whose
spec names the run as the one that saved it — the stand holds it afterwards,
the origin stays the run's. The simulated door collects the artifact records
and bytes of a pack run the way it does for the legacy pipeline; the
integration tests `TestIntegrationPackRunSavesFile` and
`…BeforeFailure` check list, download, a `kv` and a CEL `checks` widget over
the file; `TestSimulatedPackRunKeepsSavedFile` checks the transfer's owner,
retention and origin in the test world.

## Comparing and publishing package runs

A comparison of package runs reads every recorded measure: the verdict
against the baseline uses the measure's own `better` and the request's
deadband. What else differs between the runs is typed: the `inputs` section
is what each launch was given and the `package` section is the test it
pinned with its closure digest. The launch form's secrets are never part of
either — a run keeps its inputs as text only for the inputs that are not
secrets (`packrun.VisibleInputs`).

## The gallery of examples

The gallery (`internal/domain/examples`) is tests of the shipped packages
under inputs chosen to start as they are. An example is the test's address —
a major line, so it moves with the package's stable releases — and its
inputs; what it leaves out takes the input's default at the launch. The
server carries no prose: an example's id and what it is for (`smoke`,
`benchmark`, `analytics`) are the contract's enums `ExampleId` and
`ExampleUse`, and the SPA names them.

`TestEveryExampleStartsAsItIs` reads every example's package from `packs/`,
loads the test with the example's inputs, binds the stand on a provider
profile and runs the test's own `can_start`: no example is listed that
does not start. A new example is a line in the gallery, a value in the two
enums and texts in both languages of the SPA.

- `GET /catalog/examples?db_kind=` lists the gallery (public catalog, while
  `examples_enabled` is on).
- `POST /t/{slug}/examples/{id}:clone` saves the example as a preset of the
  tenant under the name the client gives.
- `POST /t/{slug}/examples/{id}:quick-run` launches it as it is; the provider
  profile is the body's, else the tenant's only ready one. The receipt is the
  package run's.

`TestE2EExamples` publishes every package of `packs/stroppy` through the
admin door — each after what it depends on — and walks the gallery.

The private run timeline (`GET /runs/{id}/timeline`) carries only the failure
and refusal parameters named in the pinned manifest. A declared parameter may
still contain a secret: public package reports omit all such values and the
raw event and result payloads, including on reads of previously saved links.
The public timeline keeps step timing and diagnostic keys.

## The tenant's queries

A tenant asks its own questions over the results its runs recorded and
saves the ones it comes back to. A query (`GET, POST /queries`,
`GET, PUT, DELETE /queries/{id}`) is a spec: a measure, optionally one
test's runs, an aggregate (`best`, `median`, `latest`), a window (`7d`,
`30d`, `90d`, `1y`, `all`), up to three columns and filters. A dimension is
a fact of the run — `test`, `pack`, `version`, `class`, `hardware`,
`origin`, `provider`, `region` —, a label the measure recorded
(`label.<key>`) or a launch input (`input.<key>`).

`POST /queries:execute` answers a spec: a row per combination of the
columns' values with the aggregate, the median, the run count and the run
that holds the value, the best first. `best` is the greater value unless the
measure was recorded with `better: lower`, a later recording winning a tie;
`median` is the interpolated median, shown with the run nearest to it. A
filter keeps the rows under one of its values; a row without that fact is
left out. Only the tenant's completed, not deleted runs count, and a query
reads the inputs from the run's snapshot of visible inputs, so a secret
input is never a column or a filter.

The builder is fed by `GET /queries:measures` (the measures the tenant's
runs recorded) and `POST /queries:catalog` (for a measure: the inputs and
labels its rows carry and the values of up to six dimensions). One query
reads at most 20,000 recorded rows and answers at most 500; more is refused
with `query_limit` — never read in part. A viewer may ask; saving needs the
member role. `TestIntegrationTenantQueries` covers the measures, the
catalog, the answers and a saved query's life.

`POST /compare:render` gives the comparison the test's own pages: the
`compare` surface once per pinned test among the runs — the results page
unless the package declares its own; a release published with the bare
`compare_auto` placeholder renders its results page — and what each run
brings to it (frames, checks, locals, window). The console overlays the
runs' series in a chart, and reads a stat and the checks as a table by run
with the difference from the baseline.

A publication is a snapshot taken when the share is created and rebuilt on
demand. For a package run it carries the pinned test, the launch inputs
without their secrets, the stand as its plan named it, the steps and the
package's words in every language, whatever the scope; the report page
(`pages.report`, the results page unless the package declares its own)
comes with the scopes `metrics` and `configs` only. The public report shows
that page without any link into the tenant. A published comparison keeps the
typed package fields beside the measures.

The lists read one surface of many runs in one call: `POST /runs:render`
for a tenant's list and `POST /admin/runs:render` for the platform's, where
a platform admin reads package runs of tenants they are no member of. The
page comes once per pinned test, the frames once per run; a run that cannot
be read is marked unavailable and leaves the rest of the set intact.

## The interpreter

`stroppy-pack-run` (`pipelines/internal/packrun`) executes one published
test's `run(ctx, i, st)` on a stand the platform provisions, deploys and
tears down around it. Its input is `spec.PackRun`, its output
`spec.PackResult` (the steps with their timing, the recorded rows, the
saved files, and the failure or refusal). The old `stroppy-run` is
untouched until 1.10.

**Admission.** Tenant members can `POST /api/v1/t/{slug}/runs` with
`test: "owner/name@version/key"` or `test: "owner/name@vN/key"`. A major
line resolves to its latest non-yanked stable release; an exact address can
name an RC. `inputs`, `bind` and `provider_profile_id` are optional. If the
profile is omitted, the tenant must have exactly one ready profile. Tenant
service tokens must send `Idempotency-Key`. The same tenant and key replay
the existing run; a different payload with the same key is refused.

`POST /api/v1/t/{slug}/runs:validate` runs the same bounded Starlark input,
stand and `can_start` checks, without creating a run or acquiring a lease.
It returns the concrete test, closure digest, topology, provider quotas and
any declared duration estimate. External bindings can supply an endpoint,
not a raw Graphene secret name. Package-defined refusals carry their field
and safe display parameters in the problem response.

The common run queue accounts for both legacy and package runs. It counts
only machines the run creates. A run above the entire provider quota is
refused; one that fits when capacity frees up waits in the queue. A run
bound to named stands takes all of their leases at admission or waits.
Admission stores the chosen Yandex subnet blocks and the published
interpreter image with the same transaction that marks the run admitted.
Submission and recovery use that stored image, the exact persisted
`spec.PackRun`, and the same Graphene run ID. A scoped registry token is
minted only at submission; it expires and its Graphene secret is removed
at finalization. A run the cloud refuses after admission because a quota
has no room (`quota_exhausted`) does not end there: the projector queues
it again under a new Graphene run ID, waiting for that quota, and its
next start is another execution. It is not looked at for two minutes
(`QuotaFreshness` and one more), so the quotas are read anew; it goes
back at most twice (`run.MaxQuotaRequeues`), a third refusal ends it with
that cause. A run that is being cancelled and a suite cell are never taken
back. The projection stores `spec.PackResult` unchanged, even
when it is partial after a failure. `GET /runs/{id}` and the run list
identify package runs by `pack.test` and `pack.closure_sha256`.

**Deleting a run.** `DELETE /api/v1/t/{slug}/runs/{id}` takes a run that
is over; one still going is refused, it has to be canceled first. The run
leaves the console at once. Its cloud resources are taken down by Graphene
in the server's own time (a cascade of a run that held machines takes
minutes, and the request does not wait for it) and are asked for again
until Graphene answers that nothing is left. The server reads no outcome
into a lost answer: a repeated ask is the confirmation.

**The run's history.** A run is one workflow of the engine, and the engine
closes a workflow at 51,200 events or 50 MB of history, without the run's
cleanup: the machines of such a run stay until the run is deleted. So
nothing in the run's workflow repeats with time. A window a metric opens,
`ctx.wait.until` and every `alert` wait in one activity
(`stroppy.metric.await`) that asks the metrics store itself and answers
when its condition holds; the console reads a step's progress from the
store. What the history holds is what changed: a step opened or closed, a
measure recorded, a file saved, a call made on a machine. A step that runs
for a day costs the history nothing while it runs.

**Phases.** Provisioning fetches the closure (`stroppy.pack.closure`: the
registry door with the run's token; the digest and every file's hash are
verified again), loads the test, evaluates its stand, binds roles to
machines and declares them at the provider. Deploying puts the host
settings on the machines (sysctl drop-ins, sysfs values, directories,
systemd units, mounts — programs with their arguments and files, never a
shell), installs docker on every machine, pulls the images, starts the
services in the order of their `after`, waits for their readiness and
checks the links. The workload is `run(ctx, i, st)`: every `ctx` primitive
is an activity. Collecting gathers the rows; teardown undoes the host settings
and, when the run succeeded and asked to keep, hands the stand over
instead of destroying it. After a failure the stand is torn down as well
(a keep is ignored), after the network snapshots. Every machine leaves a
network snapshot (addresses, routes, sockets, firewall, kernel log, disks)
as an artifact the run page links under connectivity: both ends of a
failed link (`probe`), every machine of a failed run (`failure`) or of a
completed one before teardown (`final`), and the package's own
`ctx.snapshot(m)` (`snapshot1`, `snapshot2`, …). A sysfs setting is
written only after reading a restorable prior value. For attributes that
list choices, such as transparent huge pages, the platform restores the
selected token rather than the list. Teardown undoes applied settings in
reverse order, including after a later setting fails.

**Container files.** `service` and `job` use the image's entrypoint unless
`entrypoint` supplies a nonempty argument list. Deploy callbacks receive the
bound machine, including its role and disks. Container `files` are written
verbatim and mounted read-only. For `ctx.container` and `ctx.start`, `out`
names a container directory backed by a writable directory unique to that
invocation in the agent's run workspace. The result of `ctx.container` or
`ctx.wait.done` exposes the host directory as `result.out`, or an empty
string when no output was requested. `ctx.file.read` on that machine
returns `ok=False`, empty `text` and `error="not_found"` for a missing file;
other read errors fail the activity.

**What travels.** A file crosses between the run and a machine as one
payload, and the engine refuses a payload past two mebibytes
(`spec.MaxPayloadBytes`): sent as it is, the call could not even report its
failure and would be retried without end. So it is refused by name before it
travels. `ctx.file.read` answers `ok=False` and `error="too_large"` for such
a file; `ctx.files.write`, the `files` of `service`, `job` and
`ctx.container`, and `ctx.save` fail the run with `too_large`, whose
parameters name what it was (`what`), its size as it travels (`size`; bytes
as base64) and the limit (`limit`). The size is asked before anything is
sent, so nothing reaches the machine.

A JSON file can be read without the members that make it large:
`ctx.file.read(m, path, omit = [...])` names them by dotted path, and the
machine takes them out before answering. `metrics.*.series` is `series`
under every member of `metrics`; `*` is every member of an object and every
element of an array; the last segment is a member's name. The file itself
keeps everything, and so does the answer for what stays: the machine copies
it as it was written and parses only where a path leads, whatever the size
of the file. A path of another form fails the run as a package error before
the file is read, and a file that is not one JSON value fails the activity.
Read this way a file may be up to 64 MiB on the machine; what is left of it
still has to fit the limit, or the answer is `too_large`.

A full benchmark's report is over the limit whole: the histogram of every
stream and the rows every query returned are nearly all of it (the TPC-H
full report is 24 MB, 71 KB without them), and no measure needs either. So
`std` reads a run's report without `metrics.*.series` and
`workload_reports.*.data.runs.*.*.streams.*.queries.*.rows`, and saves
stroppy's own file from the machine, whole. A report still over the limit
without them ends the run with `report_missing` and `error: too_large`.

**Links.** `link(from, to, protocol = "tcp", port = None, label = None,
local = False)` says who talks to whom: a role, a service or a job to a
role or a service. The deploy dials every link and fails when one does not
answer; the topology draws it. `port` is the one dialed, by default the
first the target declares; `local = True` is the instance on the same
machine only (what a config calls `127.0.0.1`); a service linked to itself
is a cluster, every instance reaching the others. A container that runs two
programs (Patroni and the PostgreSQL it starts) names the second one:
`process("patroni", server, 8008)` is an end of links like a service, with
the port that is its own, and is drawn apart from its container. It starts
nothing: the service does. A link that starts at a
service is a flow of its container in Graphene (`flowsOf`,
`pipelines/internal/packrun/flows.go`), so the tree of a finished run still
has it; a link from a role or a job lives in the run's plan. The bandwidth
is measured once between the same two machines, however many links join them.

**Telemetry.** Every container of the run gets `OTEL_RESOURCE_ATTRIBUTES`
(`stroppy_run_id`, `stroppy_tenant`, `stroppy_machine`, `stroppy_step`): the
labels of its series. A query of the run (a measure, an alert, a wait, the
step's progress) selects by the executor's own labels, `graphene.run` and
`graphene.namespace`, which every series of the run carries — scraped
exporter series too, which have no `stroppy_*` labels — and no container
can set. A service with a `scrape` is read by the executor
on its machine's loopback: the port the scrape names with its path
(`:9187/metrics`), else its first port (`/metrics`). A server that answers its metrics
to a named user only is asked as one: `stroppy@:8080/metrics` (a name, never
a password). The executor ships
the readings under its own credential. The
workload's own telemetry goes the same way: the executor on every machine
opens a local OTLP intake (loopback and the docker bridge, one plaintext
port), stamps the run on every resource and forwards to the door under the
executor's credential, so a container never learns the door or a token.
`ctx.collector(m)` is where a container on machine `m` sends it: `endpoint`,
an OTLP over HTTP URL and nothing else. The containers and the packages of a
run belong to the tenant, so what they learn is never a credential. A
container of `ctx.container` runs
on the host network and gets the endpoint in `OTEL_EXPORTER_OTLP_ENDPOINT`
by itself; a tool that takes its collector from a config file, as stroppy
does, reads it through the primitive (`std` writes the exporter into the
stroppy config). `endpoint` is empty where nothing collects the run's
telemetry.

**Timeouts.** The run timeout bounds the whole run (`run_timeout`
failure at the open step); a step has no limit of its own. Past the run's
bound the open action stops at once: the container of `ctx.container`,
`ctx.start` and `ctx.command` is cancelled and the agent removes it, a
`ctx.sleep` ends, and the run fails there instead of waiting for Graphene to
remove the machines. `wait.*` use their own `timeout` argument.

**Failures** are typed. `platform` names its key: `closure_unavailable`,
`provision_failed`, `machine_unavailable`, `quota_exhausted`, `too_large`,
`agent_lost`,
`docker_unavailable`, `image_pull_failed`, `deploy_failed`,
`service_not_ready`, `link_unreachable`, `metrics_unavailable`,
`run_timeout`, `refused`, and `step_timeout` on runs recorded while steps
still had a limit
(`spec.PlatformFailures`, the contract's `PackPlatformFailure`; a
`package` failure of bad code is `evaluation_failed`). The timeline marks
a failure the platform raised (`platform` on `PackRunTimelineFailure`)
and keeps the platform's own parameters — the machine, image, service,
resource, measure, path or link it failed on; the SPA owns its text.
`quota_exhausted` is a machine or a provider resource the cloud refused
because a quota has no room (its parameter `quota` names the quota when
the cloud does): the run returns to the queue instead of ending, as
described under launching. A missing right is no quota: the run fails
with the key it would have had. `too_large` is a file the engine cannot
carry between the run and a machine (under Container files).
(`runs.pack.platformFailure.<key>`). A `test` or `tool` failure keeps
only the parameters its declaration names. A `package`
failure carries the position in Starlark as
`owner/name@version/file.star:line:col` — the package and the exact
version it came from. `ctx.fail(failure, **params)` is a `test` failure
with the declared parameters; with a `cause` (a command or container
result) it is a `tool` failure with the exit code and the output tail. A
non-zero exit of a command or a container is data (`ok`, `exit_code`,
`stderr_tail`), never a failure by itself. A failed run returns its
partial result with the failure on it: the SDK carries the result in the
failure's details, the only thing Temporal keeps. A cancelled run closes
canceled, not failed.

**Refusals.** `bind.stand` is parsed and validated now and refused with
`stand_not_bound` until stands are leased (1.6). `can_start` refusals of
the package are returned as the run's refusal with the declared key,
parameters and field. A `fail()` of the stand function is answered as
`package_launch_refused` with its text as the `message` parameter — the
console shows it in words — and a stand that binds to nothing as
`pack_binding_invalid` with the cause. The message is cut at 512
characters and carries none of the launch's secret input values
(`packrun.ScrubRefusal`): a package may word its refusal with what it was
given. A stand that fails by a bug is refused the same way, told at its
position without the call stack (`host.LoadError.Summary`); the stack
stays in the diagnostic the editor and `stroppy-cloud pack test` show.
An exported file that does not evaluate leaves the launch no test to
find, and is refused the same way, with the file's own diagnostic —
never as a missing test.

A stand the launch's own options cannot bind — a kept, brought or reused
stand where a service needs a disposable machine, a reused role for a
member of the TLS group, more machines than the limit, a binding to an
existing stand that does not fit the role — is refused by a reason of its
own with what it names (`spec.BindingRefusalReasons`, mirrored by the
contract's `ErrorReason` and worded by the SPA): the worker answers the
reason beside the sentence, and the executor names each one.

**Simulation and the end-to-end contour.** `internal/packrun/sim_test.go`
runs the whole workflow on `pipeline/pkg/pipelinetest` with
`pipelines/packruntest` answering the world. It covers the happy path,
a non-zero exit as data, `ctx.fail` as a test and as a tool failure,
a package error with its position, a service never ready, the registry
down, cancellation during a step, a real run deadline, `keep` handing the
stand over and a bound stand refused.
Operator cancellation closes the run as cancelled, not `run_timeout`:
Temporal wakes a pending timer on cancellation as well as on expiry.
For a kept package run, the server reads holdings and sends extend or release
commands to `stand/stroppy-pack-run`. The run snapshot keeps the requested
retention; the current deadline comes from the actual holding. The
server's integration suite (`cmd/stroppy-cloud/application`) runs the
same workflow through its fake Graphene door with the closure fetched
from the real registry door with the real run token
(`TestIntegrationPackRun`). The simulated door replays an active run to its
cancellation point with the same registry access, keeping the emitted
history before cancellation (`TestIntegrationStandPackageRunsKeepTheirStart`).
Package telemetry names machines and services using the projected agent and
Docker resource IDs from `machine.ready` and `container.ready`, not a database
catalogue or a legacy `RunSpec`. The selected role and machine filters both
apply. Selected phases limit the requested log window to the union of their
observed intervals, including the start and excluding the finish. Each line
uses its timestamp to identify the phase, including in the live tail. With no
explicit log bounds, the server uses the exact projected closing timestamp,
not the timestamp rounded for presentation in the browser.
The local simulator writes synthetic logs from readiness milestones; those
are not workload logs.

Package admission tests use separate databases in
one PostgreSQL container so the simulated Graphene instances cannot pick up
each other's queued or recovering runs. The test binary starts the executor
worker without starting another set of test stores.
