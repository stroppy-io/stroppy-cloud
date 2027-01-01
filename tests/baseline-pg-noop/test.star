# A short transaction on pg-noop. It answers PostgreSQL's protocol and stores nothing: this is the ceiling of the load itself.
load("@stand", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/baseline@v1", "baseline", baseline_fields = "fields")
load("stroppy/pg-noop@v1", "client", "pg_noop", "url", PG_NOOP = "VERSION")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

def stand(i, env):
    db     = role("db")
    runner = role("runner", generator = True)

    server = pg_noop(on = db)

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    result = baseline(ctx, runner, address, client, i.rows, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

baseline_pg_noop = test(
    "stroppy/baseline-pg-noop", "1.0.11",
    inputs = [baseline_fields.rows, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"pg-noop": PG_NOOP},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [baseline_fields.rows], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
