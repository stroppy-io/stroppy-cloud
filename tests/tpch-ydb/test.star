# TPC-H on YDB. One machine keeps the data and runs the queries.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "at_once", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields",
     tpch_rules = "rules")
load("stroppy/ydb@v1", "client", "kernel", "url", "ydb", ydb_fields = "fields", ydb_metrics = "metrics")

def stand(i, env):
    size   = i.scale_factor * 2 * 1.5
    # A storage file is no smaller than 80 GB.
    db     = role("db", disks = [disk("data", need = (size if size > 80 else 80) + 10, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    cluster = ydb(storage = db, compute = db, version = i.version, queries = at_once(i.scale_factor, i.mode))

    return assemble([db, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")],
                    extra = database_host(db, thp = kernel.thp, sysctl = kernel.sysctl))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.ydb.first().ip)

    result = tpch(ctx, runner, address, client, i.scale_factor, i.mode, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_ydb = test(
    "stroppy/tpch-ydb", "1.0.11",
    inputs = [ydb_fields.version, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    rules = tpch_rules,
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds, pass_seconds], score = [qphh, power_seconds, throughput_seconds, pass_seconds],
    system = lambda i: {"YDB": i.version},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode], partition = [hw_class()])],
    metrics = query_metrics + ydb_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
