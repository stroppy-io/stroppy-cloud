# TPC-B on MariaDB with semi-synchronous replicas behind MaxScale. A primary and two replicas: a commit waits until a replica has the transaction. MaxScale stands in front and sends the load to the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mariadb@v1", "client", "lag_metrics", "mariadb", "url", mariadb_fields = "fields", mariadb_metrics = "metrics")
load("stroppy/maxscale@v1", "maxscale", MAXSCALE = "VERSION", PROXY = "PORT", maxscale_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.branches) * 2 + 20, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    server = mariadb(on = db, version = i.version, replication = "semi_sync", data = "data", clients = i.vus)
    proxy  = maxscale(on = front, target = server)

    return assemble([db, front, runner], [server, proxy], generator = runner, talks = [to(proxy, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.front.first().ip, PROXY)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_mariadb_semisync_maxscale = test(
    "stroppy/tpcb-mariadb-semisync-maxscale", "1.0.12",
    inputs = [mariadb_fields.version, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"MariaDB": i.version, "MaxScale": MAXSCALE},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + mariadb_metrics + lag_metrics + maxscale_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
