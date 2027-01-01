# TPC-B on MariaDB with semi-synchronous replicas. A primary and two replicas: a commit waits until a replica has the transaction.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mariadb@v1", "client", "lag_metrics", "mariadb", "url", mariadb_fields = "fields", mariadb_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.branches) * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = mariadb(on = db, version = i.version, replication = "semi_sync", data = "data", clients = i.vus)

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_mariadb_semisync = test(
    "stroppy/tpcb-mariadb-semisync", "1.0.11",
    inputs = [mariadb_fields.version, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"MariaDB": i.version},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + mariadb_metrics + lag_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
