# TPC-C on CockroachDB. One node.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/cockroach@v1", "client", "cockroach", "kernel", "url", cockroach_fields = "fields", cockroach_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.warehouses) * 1.5 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    cluster = cockroach(on = db, version = i.version, data = "data")

    return assemble([db, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")],
                    extra = database_host(db, thp = kernel.thp))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_cockroach = test(
    "stroppy/tpcc-cockroach", "1.0.11",
    inputs = [cockroach_fields.version, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"CockroachDB": i.version},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + cockroach_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
