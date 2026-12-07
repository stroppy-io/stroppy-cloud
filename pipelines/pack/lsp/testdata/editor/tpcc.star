load("@test",   "test", "input", "step", "measure", "alert", "file", "failure", "refusal", "refuse",
                "rank", "hw_class", "minutes", "seconds")
load("@stand",  "role", "disk", "service", "job", "link")
load("@source", "metric", "cel", "avg", "p95", "last")
load("@ui",     "pages", "fmt", "section", "grid", "stat", "sparkline", "chart", "percentiles",
                "table", "checks")
load("stroppy/std@v0/stroppy.star", "stroppy")    # image, arguments, progress, report schema
load("stroppy/std@v0/pages.star", "cols")          # common columns of the run table
load("stroppy/postgres@v0/postgres.star", "postgres")

STROPPY = stroppy.release("6.6.0")                 # image and argument schema of this release

# -- Inputs: the launch form; in code i.<key> --
version    = input.choice("version", postgres.versions, default = "17")
replicas   = input.int("replicas", min = 0, max = 4, default = 2)
size       = input.size("size", default = "xl")                # step of the ladder xs..3xl
warehouses = input.int("warehouses", min = 1, max = 10000, default = 1000)
warmup     = input.duration("warmup", default = minutes(5))
duration   = input.duration("duration", default = minutes(30))

# -- Steps: progress, time left, timeline, window of logs and metrics --
s_load    = step("load",
                 progress = STROPPY.progress)   # share and activities from stroppy's metrics
s_warmup  = step("warmup", expected = lambda i: i.warmup)
s_measure = step("measure", expected = lambda i: i.duration,
                 progress = STROPPY.progress)

# -- Measures: a live series during the run and a result over the step window --
tps        = measure("tps", unit = "reqps", better = "higher", by = ["tx"],
                     series = metric("sum(rate(stroppy_tx_total[30s])) by (tx)"),
                     result = avg(over = s_measure))
latency    = measure("latency", unit = "ms", better = "lower", by = ["tx", "quantile"],
                     series = metric(STROPPY.latency_ms),
                     result = last(over = s_measure))
db_cpu     = measure("db_cpu", unit = "percent", better = "lower",
                     series = metric('100 - avg(rate(node_cpu_seconds_total{mode="idle",stroppy_role="db"}[1m])) * 100'),
                     result = avg(over = s_measure))
repl_lag   = measure("repl_lag", unit = "s", better = "lower",
                     series = metric("max(pg_replication_lag_seconds)"),
                     result = p95(over = s_measure))
tpmc       = measure("tpmc", unit = "tpmC", better = "higher")         # no series: run records the result
efficiency = measure("efficiency", unit = "percent", better = "higher")

# -- A check of a series during the run: a mark on the timeline, not a failure --
lag_high = alert("lag_high", repl_lag, above = 5, level = "warn", hold = minutes(1))

# -- Files of the run --
report = file("report", kind = "json", schema = STROPPY.report_schema)
config = file("config", kind = "text")

# -- Reasons of failure and refusal: parameters match the locale placeholders --
stroppy_failed     = failure("stroppy_failed")                          # cause = the container result
report_missing     = failure("report_missing", params = ["error"])
consistency_failed = failure("consistency_failed", params = ["check"])
efficiency_low     = failure("efficiency_low", params = ["value"])
disk_too_small     = refusal("disk_too_small", field = warehouses, params = ["need_gb", "have_gb"])

# -- The stand: what the test needs; the preset decides the hardware --
def stand(i, env):
    db = role("db", count = 1 + i.replicas, size = i.size, mem = "standard",
              disks = [disk("data", gb = postgres.data_gb(env, i.warehouses), mount = "/data")])
    runner = role("runner", size = i.size, mem = "highcpu", generator = True)  # left out of the fingerprint
    conf = lambda m: {"/etc/postgresql/postgresql.conf": postgres.conf(i, m.hardware)}
    primary = service("postgres", on = db.first(), image = "postgres:" + i.version, ports = [5432],
                      files = conf, ready = ["pg_isready", "-U", "bench"], logs = postgres.log_format)
    seed = job("seed", on = db.rest(), image = primary.image, after = [primary],     # a copy of the primary's data
               cmd = lambda m: ["pg_basebackup", "-h", primary.on(db.first()).ip, "-D", "/data", "-R"])
    replica = service("replica", on = db.rest(), image = primary.image, ports = [5432], after = [seed],
                      files = conf, ready = ["pg_isready", "-U", "bench"], logs = postgres.log_format)
    exporter = service("exporter", on = db, image = postgres.exporter_image, scrape = ":9187/metrics",
                       env = lambda m: {"DATA_SOURCE_URI": m.ip + ":5432/bench"})
    return [db, runner, primary, seed, replica, exporter,
            link(runner, primary),       # the load goes to the primary
            link(db, primary)]           # replicas go to the primary for WAL

# -- When the launch is impossible: st is the bound stand --
def can_start(i, st):
    need = postgres.data_gb(st.env, i.warehouses)
    for m in st.db.all():
        have = m.disk("data").gb
        if have < need:
            refuse(disk_too_small, need_gb = need, have_gb = have)

# -- The body: actions only --
def run(ctx, i, st):
    ctx.step(s_load)
    url = "postgres://bench@%s:5432/bench" % st.postgres.first().ip
    runner = st.runner.first()

    r = ctx.container(runner, STROPPY.image, out = "/out",
                      args = STROPPY.args(url, "tpcc", steps = [stroppy.LOAD_DATA], warehouses = i.warehouses))
    if not r.ok:
        ctx.fail(stroppy_failed, cause = r)

    ctx.step(s_warmup)
    bench = ctx.start(runner, STROPPY.image, out = "/out",
                      args = STROPPY.args(url, "tpcc", steps = [stroppy.WARMUP, stroppy.RUN],
                                          warehouses = i.warehouses, warmup = i.warmup, duration = i.duration))
    ctx.wait.until(condition = STROPPY.step_started(stroppy.RUN), timeout = i.warmup + minutes(10))
    ctx.step(s_measure)
    r = ctx.wait.done(bench)
    if not r.ok:
        ctx.fail(stroppy_failed, cause = r)

    f = ctx.file.read(runner, r.out + "/report.json")
    if not f.ok:
        ctx.fail(report_missing, error = f.error)
    data = json.decode(f.text)
    ctx.save(report, data)
    ctx.save(config, ctx.file.read(st.postgres.first().machine, "/etc/postgresql/postgresql.conf").text)
    ctx.record({tpmc: data["tpmc"], efficiency: data["efficiency"]})      # one milestone
    ctx.log.info("tpcc finished", tpmc = data["tpmc"], efficiency = data["efficiency"])

    for c in data["checks"]:
        if c["status"] != "passed":
            ctx.fail(consistency_failed, check = c["name"])
    if data["efficiency"] < 85:
        ctx.fail(efficiency_low, value = data["efficiency"])

# -- The export: the only entry point, address stroppy/postgres-tpcc@v0/tpcc --
qps = measure("qps", unit = "reqps", better = "higher", series = metric("sum(stroppy_queries_per_second{})"))
tpcc = test("tpcc",
    inputs    = [version, replicas, size, warehouses, warmup, duration],
    stand     = stand,
    can_start = can_start,
    steps     = [s_load, s_warmup, s_measure],
    measures  = [tps, latency, db_cpu, repl_lag, tpmc, efficiency, qps],
    alerts    = [lag_high],
    files     = [report, config],
    failures  = [stroppy_failed, report_missing, consistency_failed, efficiency_low],
    refusals  = [disk_too_small],
    run       = run,
    pages     = pages(
        row = {                                       # column -> widget; the columns are common
            cols.subject: fmt("subject", version = version, replicas = replicas),
            cols.workload: fmt("load", warehouses = warehouses),
            cols.result:  grid(stat(tpmc.value()),
                               sparkline(tps.series()),
                               stat(latency.value(tx = "new_order", quantile = "0.99"))),
        },
        results = section("results",
            grid(stat(tpmc.value()), stat(efficiency.value()), stat(db_cpu.value()), stat(repl_lag.value())),
            chart(tps.series()),
            percentiles(latency.series()),
            checks(report.at("$.checks[*]"), ok = cel("status == 'passed'"), label = "name")),
        overview = section("errors", table(metric("sum by (operation, error_class) (stroppy_terminal_errors_total)"), sort = "count")),
        sidebar  = [version, replicas, warehouses],   # without this field: all inputs
    ),
    ranks = [rank("tpmc_best", tpmc, aggregate = "best", compare_by = [warehouses], partition = [hw_class()])],
)
