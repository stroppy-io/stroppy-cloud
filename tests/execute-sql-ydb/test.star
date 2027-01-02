# Your SQL on YDB. One machine keeps the data and runs the queries.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/execute-sql@v1", "execute_sql", execute_sql_fields = "fields")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/ydb@v1", "client", "kernel", "url", "ydb", ydb_fields = "fields", ydb_metrics = "metrics")

def stand(i, env):
    size   = 1 * 1.5
    # A storage file is no smaller than 80 GB.
    db     = role("db", disks = [disk("data", need = (size if size > 80 else 80) + 10, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    cluster = ydb(storage = db, compute = db, version = i.version)

    return assemble([db, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")],
                    extra = database_host(db, thp = kernel.thp, sysctl = kernel.sysctl))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.ydb.first().ip)

    result = execute_sql(ctx, runner, address, client, i.sql, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

execute_sql_ydb = test(
    "stroppy/execute-sql-ydb", "1.0.10",
    inputs = [ydb_fields.version, execute_sql_fields.sql, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = qps,
    system = lambda i: {"YDB": i.version},
    ranks = [rank("best", qps, aggregate = "best", compare_by = [], partition = [hw_class()])],
    metrics = transaction_metrics + ydb_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(qps.series()), chart(latency.series()))),
)
