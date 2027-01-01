# TPC-C on a database that runs elsewhere. Nothing is raised but the machine of the load.
load("@stand", "role")
load("@test", "file", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/external@v1", "external", external_fields = "fields", speaks_to = "client")
load("stroppy/protocols@v1", "NAMES")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

outside = external_fields()
# What the database speaks: stroppy has a driver for each.
protocol = input.choice("protocol", ["postgres", "mysql", "cockroach", "picodata", "ydb"], default = "postgres", facet = "system")

def stand(i, env):
    runner = role("runner", generator = True)

    server = external(runner, i.protocol, i.dsn)

    return assemble([runner], [server], generator = runner)

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), i.dsn
    client = speaks_to(i.protocol, i.drop_tables)

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_external = test(
    "stroppy/tpcc-external", "1.0.22",
    inputs = [protocol, outside.dsn, outside.drop_tables, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    rules = [rule("!root.procedures || !(root.protocol in ['picodata', 'ydb'])", "no_procedures"),
             rule("root.terminals != 'strict' || root.protocol != 'picodata'", "no_strict_terminals")],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {NAMES[i.protocol]: "external"},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures, protocol])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
