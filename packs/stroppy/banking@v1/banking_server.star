# Banking: transfers between accounts, then stroppy counts the money. Not on
# CockroachDB, which has no ROLLUP, nor on YDB (stroppy#311) and OrioleDB
# (stroppy#312), where the script does not run yet, nor on pg-noop: it has no
# money to count.
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/servers.star", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/scripts.star", "banking", "qps", "tps", "values", script_fields = "fields")
load("stroppy/std@v1/tpcc.star", "errors", tpcc_fields = "fields")

database = input.choice("database", ["postgres-17", "postgres-18", "mysql", "mariadb", "picodata"], default = "postgres-17", facet = "system")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = disk_gb(i.database, i.accounts * 0.0000001), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i.database, on = db, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = [to(chosen, label = "transactions")], extra = server_host(i.database, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, chosen = st.runner.first(), SERVERS[i.database]
    address = chosen.url(st.db.first().ip)

    result = banking(ctx, runner, address, chosen.client, i.accounts, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

banking_server = test(
    "banking_server",
    inputs = [database, script_fields.accounts, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, errors], score = tps, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(errors.value())), chart(tps.series()))),
)
