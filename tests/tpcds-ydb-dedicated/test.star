# TPC-DS on YDB Dedicated. The database is the cloud's, on machines of its own.
load("@stand", "role")
load("@test", "file", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "one_pass", "pass_seconds", "power_seconds", "qphds", "throughput_seconds", "values", tpcds_fields = "fields")
load("stroppy/ydb-managed@v1", "client", "dedicated", "url", ydb_fields = "fields")

def stand(i, env):
    runner = role("runner", generator = True)

    database = dedicated(preset = i.preset, nodes = i.nodes, storage_groups = i.storage_groups)

    return assemble([runner], [database], generator = runner)

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st)

    if i.whole:
        result = benchmark(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, bench)
    else:
        result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_ydb_dedicated = test(
    "stroppy/tpcds-ydb-dedicated", "1.0.10",
    inputs = [ydb_fields.preset, ydb_fields.nodes, ydb_fields.storage_groups, tpcds_fields.scale_factor, tpcds_fields.streams, tpcds_fields.whole, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds], score = [qphds, power_seconds, pass_seconds],
    system = lambda i: {"Managed YDB": "%s x%d" % (i.preset, i.nodes)},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams, ydb_fields.preset, ydb_fields.nodes]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, ydb_fields.preset, ydb_fields.nodes])],
    metrics = query_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
