# Baseline: a short read and write transaction over one table. Not on Picodata
# and YDB, which want a primary key the script's table lacks (stroppy#309).
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/servers.star", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/scripts.star", "baseline", "qps", "tps", "values", script_fields = "fields")
load("stroppy/std@v1/tpcc.star", "errors", tpcc_fields = "fields")

database = input.choice("database", ["postgres-17", "postgres-18", "orioledb", "mysql", "mariadb", "cockroach", "pg-noop"], default = "postgres-17", facet = "system")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = disk_gb(i.database, i.rows * 0.0000003), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i.database, on = db, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = [to(chosen, label = "transactions")], extra = server_host(i.database, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, chosen = st.runner.first(), SERVERS[i.database]
    address = chosen.url(st.db.first().ip)

    result = baseline(ctx, runner, address, chosen.client, i.rows, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

baseline_server = test(
    "baseline_server",
    inputs = [database, script_fields.rows, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, errors], score = tps, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(errors.value())), chart(tps.series()))),
)
