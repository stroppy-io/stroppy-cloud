# TPC-C on MySQL with Group Replication behind ProxySQL. Three servers agree on every transaction, one of them takes writes. Two machines with ProxySQL stand in front and send the load to the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mysql@v1", "caught_up", "client", "group_metrics", "mysql", "replicas_behind", "url", mysql_fields = "fields", mysql_metrics = "metrics")
load("stroppy/proxysql@v1", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION", proxysql_metrics = "metrics")
load("stroppy/haproxy@v1", "haproxy", haproxy_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

def stand(i, env):
    # Every commit waits for the journals: on the disk of the tables they would
    # wait for their reads and writes too. The load alone fills the binary log
    # with every row.
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.warehouses) * 2 + 20, cls = "ssd", mount = "/data"),
                                            disk("log", need = gigabytes(i.warehouses) * 2 + 20, cls = "ssd", mount = "/log")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    server = mysql(on = db, version = i.version, replication = "group", data = "data", log = "log", clients = i.vus)
    proxy  = proxysql(on = entry, target = server, clients = i.vus)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near   = haproxy(on = runner, target = proxy, port = PROXY, key = "balancer")

    return assemble([db, entry, runner], [server, proxy, near], generator = runner, talks = [to(near, label = "transactions", local = True)],
                    extra = database_host(db, journal = "/log"))

fill, settle, work = step("fill", progress = progress_of("fill")), step("settle"), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", PROXY)

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    caught_up(ctx, st.db, st.mysql, settle)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_mysql_group_proxysql = test(
    "stroppy/tpcc-mysql-group-proxysql", "1.0.17",
    inputs = [mysql_fields.version, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, settle, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"MySQL": i.version, "ProxySQL": PROXYSQL},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + mysql_metrics + group_metrics + proxysql_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures + [replicas_behind],
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
