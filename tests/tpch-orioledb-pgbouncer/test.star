# TPC-H on OrioleDB behind PgBouncer. One server behind a pooler: many clients, few server connections.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/orioledb@v1", "DISK_FACTOR", "client", "orioledb", "url", orioledb_fields = "fields", orioledb_metrics = "metrics")
load("stroppy/pgbouncer@v1", "pgbouncer", "pool_for", PGBOUNCER = "VERSION", POOL = "PORT", pgbouncer_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "at_once", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields",
     tpch_rules = "rules")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.scale_factor * 2 * DISK_FACTOR + 10, cls = "ssd", mount = "/data")])
    pooler = role("pooler")
    runner = role("runner", generator = True)

    # Every stream and every loader keeps a connection: the queries do not queue in the pooler.
    lent    = 40
    server  = orioledb(on = db, version = i.version, data = "data", clients = lent + 20, queries = at_once(i.scale_factor, i.mode))
    pool    = pgbouncer(on = pooler, target = server, clients = lent, pool = lent)

    return assemble([db, pooler, runner], [server, pool], generator = runner, talks = [to(pool, label = "queries")],
                    extra = database_host(db, huge_pages = server.huge_pages))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.pgbouncer.first().ip, POOL)

    result = tpch(ctx, runner, address, client, i.scale_factor, i.mode, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_orioledb_pgbouncer = test(
    "stroppy/tpch-orioledb-pgbouncer", "1.0.15",
    inputs = [orioledb_fields.version, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    rules = tpch_rules,
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds, pass_seconds], score = [qphh, power_seconds, throughput_seconds, pass_seconds],
    system = lambda i: {"OrioleDB": i.version, "PgBouncer": PGBOUNCER},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode], partition = [hw_class()])],
    metrics = query_metrics + orioledb_metrics + pgbouncer_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
