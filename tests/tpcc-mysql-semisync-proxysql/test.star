# TPC-C on MySQL with semi-synchronous replicas behind ProxySQL. A primary and two replicas: a commit waits until a replica has the transaction. ProxySQL stands in front and sends the load to the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mysql@v1", "client", "lag_metrics", "mysql", "url", mysql_fields = "fields", mysql_metrics = "metrics")
load("stroppy/proxysql@v1", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION", proxysql_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

# How many replicas a commit waits for.
acks = input.int("acks", min = 1, max = 2, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.warehouses) * 2 + 20, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    server = mysql(on = db, version = i.version, replication = "semi_sync", acks = i.acks, data = "data", clients = i.vus)
    proxy  = proxysql(on = front, target = server, clients = i.vus)

    return assemble([db, front, runner], [server, proxy], generator = runner, talks = [to(proxy, label = "transactions")],
                    extra = database_host(db))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.front.first().ip, PROXY)

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_mysql_semisync_proxysql = test(
    "stroppy/tpcc-mysql-semisync-proxysql", "1.0.0",
    inputs = [mysql_fields.version, acks, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc,
    system = lambda i: {"MySQL": i.version, "ProxySQL": PROXYSQL},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.procedures, acks], partition = [hw_class()])],
    metrics = transaction_metrics + mysql_metrics + lag_metrics + proxysql_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
