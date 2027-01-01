# A short transaction on PostgreSQL. One server.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/baseline@v1", "baseline", baseline_fields = "fields")
load("stroppy/postgres@v1", "client", "postgres", "url", postgres_fields = "fields", postgres_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.rows * 0.0000003 * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = postgres(on = db, version = i.version, data = "data", clients = i.vus)

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db, huge_pages = server.huge_pages))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    result = baseline(ctx, runner, address, client, i.rows, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

baseline_postgres = test(
    "stroppy/baseline-postgres", "1.0.11",
    inputs = [postgres_fields.version, baseline_fields.rows, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"PostgreSQL": i.version},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [baseline_fields.rows], partition = [hw_class()])],
    metrics = transaction_metrics + postgres_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
