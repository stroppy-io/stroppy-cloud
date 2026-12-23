# TPC-DS on one server, the database chosen at launch. Not on CockroachDB,
# which has no ROLLUP, nor on pg-noop: a query it does not run takes no time.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/servers@v1", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "one_pass", "pass_seconds", "power_seconds", "qphds", "throughput_seconds", "values",
     tpcds_fields = "fields")

database = input.choice("database", ["postgres-17", "postgres-18", "orioledb", "mysql", "mariadb", "ydb"], default = "postgres-17", facet = "system")
# The power, throughput and maintenance phases, or every query once.
whole = input.bool("whole", default = True, facet = "workload")

# Analytic queries: many cores for one query, room for sorts and hashes.
ANALYTIC = {"max_parallel_workers_per_gather": 4, "work_mem": "256MB", "jit": "off"}

def stand(i, env):
    db     = role("db", disks = [disk("data", need = disk_gb(i.database, i.scale_factor * 2), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i.database, on = db, data = "data", clients = 40, settings = ANALYTIC if SERVERS[i.database].name in ["PostgreSQL", "OrioleDB"] else {})

    return assemble([db, runner], [chosen], generator = runner, talks = [to(chosen, label = "queries")], extra = server_host(i.database, db, chosen))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, chosen = st.runner.first(), SERVERS[i.database]
    address = chosen.url(st.db.first().ip)

    if i.whole:
        result = benchmark(ctx, runner, address, chosen.client, i.scale_factor, i.streams, bench)
    else:
        result = one_pass(ctx, runner, address, chosen.client, i.scale_factor, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_server = test(
    "stroppy/tpcds-server", "1.0.0",
    inputs = [database, tpcds_fields.scale_factor, tpcds_fields.streams, whole],
    rules = [rule("!root.whole || root.database != 'ydb'", "only_a_pass")],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds], score = qphds, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()])],
    metrics = query_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
