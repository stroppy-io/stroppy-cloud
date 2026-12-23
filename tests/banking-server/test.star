# Banking: transfers between accounts, then stroppy counts the money. Not on
# CockroachDB, which has no ROLLUP, nor on YDB (stroppy#311) and OrioleDB
# (stroppy#312), where the script does not run yet, nor on pg-noop: it has no
# money to count.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/banking@v1", "banking", banking_fields = "fields")
load("stroppy/servers@v1", "brought", "disk_gb", "machines", "reach", "server", "server_host", "system_of", "talks_to")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

database = input.choice("database", ["postgres-17", "postgres-18", "mysql", "mariadb", "picodata", "external", "own-image"], default = "postgres-17", facet = "system")

def stand(i, env):
    db     = role("db", count = machines(i), disks = [disk("data", need = disk_gb(i.database, i.accounts * 0.0000001), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i, on = db, runner = runner, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = talks_to(chosen, "transactions"),
                    extra = server_host(i, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, base = st.runner.first(), reach(i, st.db)

    result = banking(ctx, runner, base.url, base.client, i.accounts, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

banking_server = test(
    "stroppy/banking-server", "1.0.0",
    inputs = [database, banking_fields.accounts, stroppy_fields.vus, stroppy_fields.duration] + brought(["postgres", "mysql", "picodata"]),
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps, system = system_of,
    ranks = [rank("best", tps, aggregate = "best", compare_by = [banking_fields.accounts], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
