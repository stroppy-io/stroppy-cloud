# A short transaction on CockroachDB. One node.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/baseline@v1", "baseline", baseline_fields = "fields")
load("stroppy/cockroach@v1", "client", "cockroach", "kernel", "url", cockroach_fields = "fields", cockroach_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.rows * 0.0000003 * 1.5 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    cluster = cockroach(on = db, version = i.version, data = "data")

    return assemble([db, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")],
                    extra = database_host(db, thp = kernel.thp))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    result = baseline(ctx, runner, address, client, i.rows, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

baseline_cockroach = test(
    "stroppy/baseline-cockroach", "1.0.11",
    inputs = [cockroach_fields.version, baseline_fields.rows, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"CockroachDB": i.version},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [baseline_fields.rows], partition = [hw_class()])],
    metrics = transaction_metrics + cockroach_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
