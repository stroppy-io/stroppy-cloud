load("@test",   "input", "measure", "alert", "failure", "refusal", "refuse", "minutes")
load("@source", "metric", "cel", "avg", "p95", "last")
load("@ui",     "section", "grid", "stat", "chart", "percentiles", "table", "checks")
load("stroppy/cockroach@v0/cockroach.star", "cockroach")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/picodata@v0/picodata.star", "picodata")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/machines.star", "machines")
load("stroppy/std@v0/stroppy.star", "stroppy")    # image, arguments, progress, report schema
load("stroppy/std@v0/workload.star", "benchmark", "qps", "tps", "report", "step_measure")
load("stroppy/ydb@v0/ydb.star", "ydb")

STROPPY = stroppy.release("6.7.1")                 # image and argument schema of this release

# -- Inputs: the launch form; in code i.<key>. The engine brings its own
# (version, replicas, HA, pooling, tuning, machines), the shared benchmark
# the runs and the client. --
warehouses = input.int("warehouses", min = 1, max = 100000, default = 1, facet = "scale")

# The old planning budget: 0.1 GB a warehouse.
def data(i):
    return i.warehouses * 0.1

def parameters(i):
    return {"scale-factor": i.warehouses}

# -- Measures beyond the shared ones: a live series during the run and a
# result over the measure window --
latency    = measure("latency", unit = "ms", better = "lower", by = ["tx", "quantile"],
                     series = metric(STROPPY.latency_ms),
                     result = last(over = step_measure))
db_cpu     = measure("db_cpu", unit = "percent", better = "lower",
                     series = metric('100 - avg(rate(node_cpu_seconds_total{mode="idle",%s}[1m])) * 100' % machines.host_of("db")),
                     result = avg(over = step_measure))
repl_lag   = measure("repl_lag", unit = "s", better = "lower",
                     series = metric("max(pg_replication_lag_seconds)"),
                     result = p95(over = step_measure))
# The value is stroppy's report's only; the series is the live New-Order rate per minute it stands on.
tpmc       = measure("tpmc", unit = "tpmC", better = "higher", series = metric('sum(rate(stroppy_tx_commits_total{tx_name="new_order"}[1m])) * 60'))
score = struct(kind = "tpcc.compliance", field = "tpm_c", measure = tpmc)

# -- A check of a series during the run: a mark on the timeline, not a failure --
lag_high = alert("lag_high", repl_lag, above = 5, level = "warn", hold = minutes(1))

# -- Reasons of failure and refusal: parameters match the locale placeholders --
consistency_failed = failure("consistency_failed", params = ["check"])
disk_too_small     = refusal("disk_too_small", field = warehouses, params = ["need_gb", "have_gb"])

# -- When the launch is impossible: st is the bound stand (a brought
# machine's disk may be smaller than the data the warehouses take) --
def can_start(i, st):
    need = int(data(i) * 3 + 2)
    for m in st.db.all():
        have = m.disk("data").gb
        if have < need:
            refuse(disk_too_small, need_gb = need, have_gb = have)

# -- A run's own check: a compliant run's mix and response times hold --
def check_consistency(ctx, data):
    for payload in data.get("workload_reports", []):
        if payload.get("kind") == "tpcc.compliance" and payload.get("schema") == 1 and payload.get("status") == "ok":
            compliance = payload["data"]
            if compliance.get("compliance_applicable"):
                for check in ["mix_compliant", "response_compliant"]:
                    if compliance.get(check) == False:
                        ctx.fail(consistency_failed, check = check)

# -- The same test on every other engine of the catalog, through the shared
# benchmark: the load is a step of its own, tpmC comes from the compliance
# report, and a compliant run's mix and response times are checked. --
def tx(key, engine):
    return benchmark(key, engine, "tpcc/tx", [warehouses], data, parameters, scale = warehouses,
                     headline = tpmc, score = score, measure_from = "workload",
                     more_failures = [consistency_failed], after_run = check_consistency)

tpcc_orioledb = tx("tpcc_orioledb", orioledb)
tpcc_mysql = tx("tpcc_mysql", mysql)
tpcc_mariadb = tx("tpcc_mariadb", mariadb)
tpcc_cockroach = tx("tpcc_cockroach", cockroach)
tpcc_ydb = tx("tpcc_ydb", ydb)
tpcc_picodata = tx("tpcc_picodata", picodata)

# -- TPC-C on PostgreSQL: the engine's stand, the shared runs, and the
# test's own series, alert, check and refusal on top --
tpcc = benchmark("tpcc", postgres, "tpcc/tx", [warehouses], data, parameters, scale = warehouses,
    headline = tpmc, score = score, measure_from = "workload",
    more_measures = [latency, db_cpu, repl_lag], alerts = [lag_high], more_failures = [consistency_failed],
    can_start = can_start, refusals = [disk_too_small], after_run = check_consistency,
    page = {
        "results": section("results",
            grid(stat(tpmc.value()), stat(qps.value()), stat(db_cpu.value()), stat(repl_lag.value())),
            chart(tps.series()),
            percentiles(latency.series()),
            checks(report.at("$.workload_reports[?(@.kind == 'tpcc.compliance')].data.transactions[*]"), ok = cel("failed == 0"), label = "name")),
        "overview": section("errors", table(metric("sum by (operation, error_class) (stroppy_terminal_errors_total)"), sort = "count")),
    })
