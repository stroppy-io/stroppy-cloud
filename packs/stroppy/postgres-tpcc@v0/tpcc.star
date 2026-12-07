load("@test",   "test", "input", "step", "measure", "alert", "file", "failure", "refusal", "refuse",
                "rank", "hw_class", "minutes", "seconds")
load("@stand",  "role", "disk", "service", "job", "link")
load("@source", "metric", "cel", "avg", "p95", "last")
load("@ui",     "pages", "fmt", "section", "grid", "stat", "sparkline", "chart", "percentiles",
                "table", "checks")
load("stroppy/cockroach@v0/cockroach.star", "cockroach")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/picodata@v0/picodata.star", "picodata")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/pages.star", "cols")          # common columns of the run table
load("stroppy/std@v0/stroppy.star", "stroppy")    # image, arguments, progress, report schema
load("stroppy/std@v0/workload.star", "benchmark", "report_totals", "qps", "errors", "load_duration", "latencies", "tps")
load("stroppy/ydb@v0/ydb.star", "ydb")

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


# -- A check of a series during the run: a mark on the timeline, not a failure --
lag_high = alert("lag_high", repl_lag, above = 5, level = "warn", hold = minutes(1))

# -- Files of the run --
report = file("report", kind = "json", schema = STROPPY.report_schema)

# -- Reasons of failure and refusal: parameters match the locale placeholders --
stroppy_failed     = failure("stroppy_failed")                          # cause = the container result
report_missing     = failure("report_missing", params = ["error"])
consistency_failed = failure("consistency_failed", params = ["check"])
report_invalid = failure("report_invalid")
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
def read_report(ctx, runner, result):
    artifact = ctx.file.read(runner, result.out + "/report.json")
    if not artifact.ok:
        ctx.fail(report_missing, error = artifact.error)
    data = json.decode(artifact.text, default = None)
    if type(data) != "dict" or data.get("schema") != 4 or data.get("kind") != "run" or data.get("workload") != "tpcc/tx" or type(data.get("metrics")) != "dict" or type(data.get("errors")) != "dict":
        ctx.fail(report_invalid)
    return data

def run(ctx, i, st):
    ctx.step(s_load)
    runner = st.runner.first()
    url = "postgres://bench@%s:5432/bench" % st.postgres.first().ip
    setup = ctx.container(runner, STROPPY.image, out = "/out", args = STROPPY.args(
        "tpcc/tx", "pg", url, {"scale-factor": i.warehouses, "no-steps": "warmup,workload"}))
    if not setup.ok:
        ctx.fail(stroppy_failed, cause = setup)
    load_values = report_totals(read_report(ctx, runner, setup))
    if i.warmup.seconds > 0:
        ctx.step(s_warmup)
    else:
        ctx.step(s_measure)
    bench = ctx.start(runner, STROPPY.image, out = "/out", args = STROPPY.args(
        "tpcc/tx", "pg", url, {"scale-factor": i.warehouses, "steps": "warmup,workload", "warmup": str(i.warmup)}, duration = i.duration))
    if i.warmup.seconds > 0:
        ctx.wait.until(condition = STROPPY.step_started(stroppy.RUN), timeout = i.warmup + minutes(10))
        ctx.step(s_measure)
    result = ctx.wait.done(bench)
    if not result.ok:
        ctx.fail(stroppy_failed, cause = result)
    data = read_report(ctx, runner, result)
    ctx.save(report, data)
    values = report_totals(data)
    if load_duration in load_values:
        values[load_duration] = load_values[load_duration]
    compliance = None
    for payload in data.get("workload_reports", []):
        if payload.get("kind") == "tpcc.compliance" and payload.get("schema") == 1 and payload.get("status") == "ok":
            compliance = payload["data"]
            if compliance.get("tpm_c", 0) > 0:
                values[tpmc] = compliance["tpm_c"]
    ctx.record(values)      # one milestone
    if compliance and compliance.get("compliance_applicable"):
        for check in ["mix_compliant", "response_compliant"]:
            if compliance.get(check) == False:
                ctx.fail(consistency_failed, check = check)

# -- The same test on every other engine of the catalog, through the shared
# benchmark: the load is a step of its own, tpmC comes from the compliance
# report. The old planning budget: 0.1 GB a warehouse. --
tx_warehouses = input.int("warehouses", min = 1, max = 10000, default = 1)

def tx(key, engine):
    return benchmark(key, engine, "tpcc/tx", [tx_warehouses], lambda i: i.warehouses * 0.1,
                     lambda i: {"scale-factor": i.warehouses}, scale = tx_warehouses,
                     headline = tpmc, score = struct(kind = "tpcc.compliance", field = "tpm_c", measure = tpmc),
                     measure_from = "workload")

tpcc_orioledb = tx("tpcc_orioledb", orioledb)
tpcc_mysql = tx("tpcc_mysql", mysql)
tpcc_mariadb = tx("tpcc_mariadb", mariadb)
tpcc_cockroach = tx("tpcc_cockroach", cockroach)
tpcc_ydb = tx("tpcc_ydb", ydb)
tpcc_picodata = tx("tpcc_picodata", picodata)

# -- The export: the only entry point, address stroppy/postgres-tpcc@v0/tpcc --
tpcc = test("tpcc",
    inputs    = [version, replicas, size, warehouses, warmup, duration],
    stand     = stand,
    can_start = can_start,
    steps     = [s_load, s_warmup, s_measure],
    measures  = [tps, latency, db_cpu, repl_lag, tpmc, qps, errors, load_duration] + [m for m, _, _ in latencies],
    alerts    = [lag_high],
    files     = [report],
    failures  = [stroppy_failed, report_missing, consistency_failed, report_invalid],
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
            grid(stat(tpmc.value()), stat(qps.value()), stat(db_cpu.value()), stat(repl_lag.value())),
            chart(tps.series()),
            percentiles(latency.series()),
            checks(report.at("$.workload_reports[?(@.kind == 'tpcc.compliance')].data.transactions[*]"), ok = cel("failed == 0"), label = "name")),
        overview = section("errors", table(metric("sum by (operation, error_class) (stroppy_terminal_errors_total)"), sort = "count")),
        sidebar  = [version, replicas, warehouses],   # without this field: all inputs
    ),
    ranks = [rank("tpmc_best", tpmc, aggregate = "best", compare_by = [warehouses], partition = [hw_class()])],
)
