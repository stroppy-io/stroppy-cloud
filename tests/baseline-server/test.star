# Baseline: a short read and write transaction over one table. Not on Picodata
# and YDB, which want a primary key the script's table lacks (stroppy#309).
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/baseline@v1", "baseline", baseline_fields = "fields")
load("stroppy/servers@v1", "brought", "disk_gb", "machines", "reach", "server", "server_host", "system_of", "talks_to")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

database = input.choice("database", ["postgres-17", "postgres-18", "orioledb", "mysql", "mariadb", "cockroach", "pg-noop", "external", "own-image", "noop"], default = "postgres-17", facet = "system")

def stand(i, env):
    db     = role("db", count = machines(i), disks = [disk("data", need = disk_gb(i.database, i.rows * 0.0000003), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i, on = db, runner = runner, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = talks_to(chosen, "transactions"),
                    extra = server_host(i, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, base = st.runner.first(), reach(i, st.db)

    result = baseline(ctx, runner, base.url, base.client, i.rows, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

baseline_server = test(
    "stroppy/baseline-server", "1.0.0",
    inputs = [database, baseline_fields.rows, stroppy_fields.vus, stroppy_fields.duration] + brought(["postgres", "mysql", "cockroach"]),
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps, system = system_of,
    ranks = [rank("best", tps, aggregate = "best", compare_by = [baseline_fields.rows], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
