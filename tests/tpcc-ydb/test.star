# TPC-C on YDB. One machine keeps the data and runs the queries.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")
load("stroppy/ydb@v1", "client", "kernel", "url", "ydb", ydb_fields = "fields", ydb_metrics = "metrics")

def stand(i, env):
    size   = gigabytes(i.warehouses) * 1.5
    # A storage file is no smaller than 80 GB.
    db     = role("db", disks = [disk("data", need = (size if size > 80 else 80) + 10, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    cluster = ydb(storage = db, compute = db, version = i.version)

    return assemble([db, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")],
                    extra = database_host(db, thp = kernel.thp, sysctl = kernel.sysctl))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.ydb.first().ip)

    load_data(ctx, runner, address, client, i.warehouses, fill, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_ydb = test(
    "stroppy/tpcc-ydb", "1.0.12",
    inputs = [ydb_fields.version, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"YDB": i.version},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals], partition = [hw_class()])],
    metrics = transaction_metrics + ydb_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
