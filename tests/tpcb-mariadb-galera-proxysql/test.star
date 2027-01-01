# TPC-B on MariaDB with Galera behind ProxySQL. Three servers certify every transaction together, the load goes to one of them; the journals lie on disks of their own. Two machines with ProxySQL stand in front and send the load to the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/haproxy@v1", "haproxy", haproxy_metrics = "metrics")
load("stroppy/mariadb@v1", "client", "galera_metrics", "mariadb", "url", mariadb_fields = "fields", mariadb_metrics = "metrics")
load("stroppy/proxysql@v1", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION", proxysql_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

def stand(i, env):
    # Every commit waits for the journals: on the disk of the tables they would
    # wait for their reads and writes too. The load alone fills the binary log
    # with every row.
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.branches) * 2 + 20, cls = "ssd", mount = "/data"),
                                            disk("log", need = gigabytes(i.branches) * 2 + 20, cls = "ssd", mount = "/log")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    server = mariadb(on = db, version = i.version, replication = "galera", data = "data", log = "log", clients = i.vus)
    proxy  = proxysql(on = entry, target = server, clients = i.vus)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near   = haproxy(on = runner, target = proxy, port = PROXY, key = "balancer")

    return assemble([db, entry, runner], [server, proxy, near], generator = runner, talks = [to(near, label = "transactions", local = True)],
                    extra = database_host(db, journal = "/log"))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", PROXY)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_mariadb_galera_proxysql = test(
    "stroppy/tpcb-mariadb-galera-proxysql", "1.0.12",
    inputs = [mariadb_fields.version, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"MariaDB": i.version, "ProxySQL": PROXYSQL},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + mariadb_metrics + galera_metrics + proxysql_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
