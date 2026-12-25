# TPC-C on one OrioleDB.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/orioledb@v1", "DISK_FACTOR", "client", "orioledb", "url", orioledb_fields = "fields", orioledb_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.warehouses) * DISK_FACTOR + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = orioledb(on = db, version = i.version, data = "data", clients = i.vus)

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db, huge_pages = server.huge_pages))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_orioledb = test(
    "stroppy/tpcc-orioledb", "1.0.1",
    inputs = [orioledb_fields.version, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc, system = lambda i: {"OrioleDB": i.version},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + orioledb_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
