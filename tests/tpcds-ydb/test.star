# TPC-DS on YDB. One machine keeps the data and runs the queries.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "one_pass", "pass_seconds", "power_seconds", "query_streams", "throughput_seconds", "values", tpcds_fields = "fields")
load("stroppy/ydb@v1", "client", "kernel", "url", "ydb", ydb_fields = "fields", ydb_metrics = "metrics")

def stand(i, env):
    size   = i.scale_factor * 2 * 1.5
    # A storage file is no smaller than 80 GB.
    db     = role("db", disks = [disk("data", need = (size if size > 80 else 80) + 10, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    cluster = ydb(storage = db, compute = db, version = i.version, queries = i.streams)

    return assemble([db, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")],
                    extra = database_host(db, thp = kernel.thp, sysctl = kernel.sysctl))

bench, streams = step("bench", progress = progress_of("bench")), step("streams", progress = progress_of("streams"))
report, streams_report = file("report"), file("streams_report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.ydb.first().ip)

    result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

    several = query_streams(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, streams)
    ctx.save(streams_report, m = runner, path = several.path)
    ctx.record(values(several))

tpcds_ydb = test(
    "stroppy/tpcds-ydb", "1.0.1",
    inputs = [ydb_fields.version, tpcds_fields.scale_factor, tpcds_fields.streams, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench, streams],
    measures = [pass_seconds, queries_per_hour, power_seconds, throughput_seconds], score = pass_seconds,
    system = lambda i: {"YDB": i.version},
    ranks = [rank("best", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()])],
    metrics = query_metrics + ydb_metrics,
    files = [report, streams_report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(pass_seconds.value()), stat(power_seconds.value()), stat(throughput_seconds.value())), chart(queries_per_hour.series()))),
)
