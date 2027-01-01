# Your SQL on a database that runs elsewhere. Nothing is raised but the machine of the load.
load("@stand", "role")
load("@test", "file", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/execute-sql@v1", "execute_sql", execute_sql_fields = "fields")
load("stroppy/external@v1", "external", external_fields = "fields", speaks_to = "client")
load("stroppy/protocols@v1", "NAMES")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

outside = external_fields()
# What the database speaks: stroppy has a driver for each.
protocol = input.choice("protocol", ["postgres", "mysql", "cockroach", "picodata", "ydb"], default = "postgres", facet = "system")

def stand(i, env):
    runner = role("runner", generator = True)

    server = external(runner, i.protocol, i.dsn)

    return assemble([runner], [server], generator = runner)

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), i.dsn
    client = speaks_to(i.protocol, i.drop_tables)

    result = execute_sql(ctx, runner, address, client, i.sql, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

execute_sql_external = test(
    "stroppy/execute-sql-external", "1.0.15",
    inputs = [protocol, outside.dsn, outside.drop_tables, execute_sql_fields.sql, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = qps,
    system = lambda i: {NAMES[i.protocol]: "external"},
    ranks = [rank("best", qps, aggregate = "best", compare_by = [protocol])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(qps.series()), chart(latency.series()))),
)
