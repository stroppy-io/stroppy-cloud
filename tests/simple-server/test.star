# Simple: lookups and writes by key, one table.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/servers@v1", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/simple@v1", "simple")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

database = input.choice("database", SERVERS.keys(), default = "postgres-17", facet = "system")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = disk_gb(i.database, 1), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i.database, on = db, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = [to(chosen, label = "transactions")], extra = server_host(i.database, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, chosen = st.runner.first(), SERVERS[i.database]
    address = chosen.url(st.db.first().ip)

    result = simple(ctx, runner, address, chosen.client, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

simple_server = test(
    "stroppy/simple-server", "1.0.0",
    inputs = [database, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = qps, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    ranks = [rank("best", qps, aggregate = "best", compare_by = [], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(qps.series()), chart(latency.series()))),
)
