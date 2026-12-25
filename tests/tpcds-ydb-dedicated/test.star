# TPC-DS on YDB Dedicated. The database is the cloud's, on machines of its own.
load("@stand", "role")
load("@test", "file", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "one_pass", "pass_seconds", "power_seconds", "query_streams", "throughput_seconds", "values", tpcds_fields = "fields")
load("stroppy/ydb-managed@v1", "client", "dedicated", "url", ydb_fields = "fields")

def stand(i, env):
    runner = role("runner", generator = True)

    database = dedicated(preset = i.preset, nodes = i.nodes, storage_groups = i.storage_groups)

    return assemble([runner], [database], generator = runner)

bench, streams = step("bench", progress = progress_of("bench")), step("streams", progress = progress_of("streams"))
report, streams_report = file("report"), file("streams_report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st)

    result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

    several = query_streams(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, streams)
    ctx.save(streams_report, m = runner, path = several.path)
    ctx.record(values(several))

tpcds_ydb_dedicated = test(
    "stroppy/tpcds-ydb-dedicated", "1.0.1",
    inputs = [ydb_fields.preset, ydb_fields.nodes, ydb_fields.storage_groups, tpcds_fields.scale_factor, tpcds_fields.streams, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench, streams],
    measures = [pass_seconds, queries_per_hour, power_seconds, throughput_seconds], score = pass_seconds,
    system = lambda i: {"Managed YDB": "%s x%d" % (i.preset, i.nodes)},
    ranks = [rank("best", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams, ydb_fields.preset, ydb_fields.nodes])],
    metrics = query_metrics,
    files = [report, streams_report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(pass_seconds.value()), stat(power_seconds.value()), stat(throughput_seconds.value())), chart(queries_per_hour.series()))),
)
