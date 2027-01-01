# Your SQL on PostgreSQL. One server.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/execute-sql@v1", "execute_sql", execute_sql_fields = "fields")
load("stroppy/postgres@v1", "client", "postgres", "url", postgres_fields = "fields", postgres_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = 1 * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = postgres(on = db, version = i.version, data = "data", clients = i.vus)

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db, huge_pages = server.huge_pages))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    result = execute_sql(ctx, runner, address, client, i.sql, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

execute_sql_postgres = test(
    "stroppy/execute-sql-postgres", "1.0.11",
    inputs = [postgres_fields.version, execute_sql_fields.sql, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = qps,
    system = lambda i: {"PostgreSQL": i.version},
    ranks = [rank("best", qps, aggregate = "best", compare_by = [], partition = [hw_class()])],
    metrics = transaction_metrics + postgres_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(qps.series()), chart(latency.series()))),
)
