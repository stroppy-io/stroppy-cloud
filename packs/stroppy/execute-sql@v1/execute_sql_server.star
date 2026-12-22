# Your own SQL as the load, over and over in every session.
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/servers.star", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/scripts.star", "execute_sql", "qps", "values", script_fields = "fields")
load("stroppy/std@v1/tpcc.star", "errors", tpcc_fields = "fields")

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

    result = execute_sql(ctx, runner, address, chosen.client, i.sql, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

execute_sql_server = test(
    "execute_sql_server",
    inputs = [database, script_fields.sql, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [qps, errors], score = qps, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qps.value()), stat(errors.value())), chart(qps.series()))),
)
