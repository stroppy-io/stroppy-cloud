# Your own SQL as the load, over and over in every session.
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/execute-sql@v1", "execute_sql", execute_sql_fields = "fields")
load("stroppy/servers@v1", "SERVERS", "brought", "disk_gb", "machines", "reach", "server", "server_host", "system_of", "talks_to")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

database = input.choice("database", SERVERS.keys(), default = "postgres-17", facet = "system")

def stand(i, env):
    db     = role("db", count = machines(i), disks = [disk("data", need = disk_gb(i.database, 1), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i, on = db, runner = runner, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = talks_to(chosen, "transactions"),
                    extra = server_host(i, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, base = st.runner.first(), reach(i, st.db)

    result = execute_sql(ctx, runner, base.url, base.client, i.sql, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

execute_sql_server = test(
    "stroppy/execute-sql-server", "1.0.0",
    inputs = [database, execute_sql_fields.sql, stroppy_fields.vus, stroppy_fields.duration] + brought(),
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = qps, system = system_of,
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(qps.series()), chart(latency.series()))),
)
