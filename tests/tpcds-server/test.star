# TPC-DS on one server, the database chosen at launch. Not on CockroachDB,
# which has no ROLLUP, nor on pg-noop: a query it does not run takes no time.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/servers@v1", "SERVERS", "brought", "disk_gb", "machines", "reach", "server", "server_host", "speaks", "system_of", "talks_to")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "one_pass", "pass_seconds", "power_seconds", "qphds", "throughput_seconds", "values",
     tpcds_fields = "fields")

database = input.choice("database", ["postgres-17", "postgres-18", "orioledb", "mysql", "mariadb", "ydb", "external", "own-image"], default = "postgres-17", facet = "system")
# The power, throughput and maintenance phases, or every query once.
whole = input.bool("whole", default = True, facet = "workload")

# Analytic queries: many cores for one query, room for sorts and hashes.
ANALYTIC = {"max_parallel_workers_per_gather": 4, "work_mem": "256MB", "jit": "off"}

def stand(i, env):
    db     = role("db", count = machines(i), disks = [disk("data", need = disk_gb(i.database, i.scale_factor * 2), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i, on = db, runner = runner, data = "data", clients = 40, settings = ANALYTIC if SERVERS[i.database].name in ["PostgreSQL", "OrioleDB"] else {})

    return assemble([db, runner], [chosen], generator = runner, talks = talks_to(chosen, "queries"),
                    extra = server_host(i, db, chosen))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, base = st.runner.first(), reach(i, st.db)

    if i.whole:
        result = benchmark(ctx, runner, base.url, base.client, i.scale_factor, i.streams, i.query_timeout, bench)
    else:
        result = one_pass(ctx, runner, base.url, base.client, i.scale_factor, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_server = test(
    "stroppy/tpcds-server", "1.0.0",
    inputs = [database, tpcds_fields.scale_factor, tpcds_fields.streams, whole, stroppy_fields.query_timeout] + brought(["postgres", "mysql", "ydb"]),
    rules = [rule("!root.whole || !" + speaks(["ydb"]), "only_a_pass")],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds], score = qphds, system = system_of,
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()])],
    metrics = query_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
