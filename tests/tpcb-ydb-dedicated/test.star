# TPC-B on YDB Dedicated. The database is the cloud's, on machines of its own.
load("@stand", "role")
load("@test", "file", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "tpcb", tpcb_fields = "fields")
load("stroppy/ydb-managed@v1", "client", "dedicated", "url", ydb_fields = "fields")

def stand(i, env):
    runner = role("runner", generator = True)

    database = dedicated(preset = i.preset, nodes = i.nodes, storage_groups = i.storage_groups)

    return assemble([runner], [database], generator = runner)

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_ydb_dedicated = test(
    "stroppy/tpcb-ydb-dedicated", "1.0.0",
    inputs = [ydb_fields.preset, ydb_fields.nodes, ydb_fields.storage_groups, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"Managed YDB": "%s x%d" % (i.preset, i.nodes)},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, ydb_fields.preset, ydb_fields.nodes])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
