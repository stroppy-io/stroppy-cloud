# TPC-C on YDB Dedicated. The database is the cloud's, on machines of its own.
load("@stand", "role")
load("@test", "file", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")
load("stroppy/ydb-managed@v1", "client", "dedicated", "url", ydb_fields = "fields")

def stand(i, env):
    runner = role("runner", generator = True)

    database = dedicated(preset = i.preset, nodes = i.nodes, storage_groups = i.storage_groups)

    return assemble([runner], [database], generator = runner)

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st)

    load_data(ctx, runner, address, client, i.warehouses, fill, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_ydb_dedicated = test(
    "stroppy/tpcc-ydb-dedicated", "1.0.10",
    inputs = [ydb_fields.preset, ydb_fields.nodes, ydb_fields.storage_groups, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"Managed YDB": "%s x%d" % (i.preset, i.nodes)},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, ydb_fields.preset, ydb_fields.nodes])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
