# TPC-H on a database that runs elsewhere. Nothing is raised but the machine of the load.
load("@stand", "role")
load("@test", "file", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/external@v1", "external", external_fields = "fields", speaks_to = "client")
load("stroppy/protocols@v1", "NAMES")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "at_once", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields",
     tpch_rules = "rules")

outside = external_fields()
# What the database speaks: stroppy has a driver for each.
protocol = input.choice("protocol", ["postgres", "mysql", "cockroach"], default = "postgres", facet = "system")

def stand(i, env):
    runner = role("runner", generator = True)

    server = external(runner, i.protocol, i.dsn)

    return assemble([runner], [server], generator = runner)

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), i.dsn
    client = speaks_to(i.protocol, i.drop_tables)

    result = tpch(ctx, runner, address, client, i.scale_factor, i.mode, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_external = test(
    "stroppy/tpch-external", "1.0.13",
    inputs = [protocol, outside.dsn, outside.drop_tables, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    rules = tpch_rules,
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds, pass_seconds], score = [qphh, power_seconds, throughput_seconds, pass_seconds],
    system = lambda i: {NAMES[i.protocol]: "external"},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, protocol]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, protocol])],
    metrics = query_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
