# TPC-B on MySQL with semi-synchronous replicas behind ProxySQL. A primary and two replicas: a commit waits until a replica has the transaction. ProxySQL stands in front and sends the load to the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mysql@v1", "client", "lag_metrics", "mysql", "url", mysql_fields = "fields", mysql_metrics = "metrics")
load("stroppy/proxysql@v1", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION", proxysql_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

# How many replicas a commit waits for.
acks = input.int("acks", min = 1, max = 2, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.branches) * 2 + 20, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    server = mysql(on = db, version = i.version, replication = "semi_sync", acks = i.acks, data = "data", clients = i.vus)
    proxy  = proxysql(on = front, target = server, clients = i.vus)

    return assemble([db, front, runner], [server, proxy], generator = runner, talks = [to(proxy, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.front.first().ip, PROXY)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_mysql_semisync_proxysql = test(
    "stroppy/tpcb-mysql-semisync-proxysql", "1.0.10",
    inputs = [mysql_fields.version, acks, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"MySQL": i.version, "ProxySQL": PROXYSQL},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures, acks], partition = [hw_class()])],
    metrics = transaction_metrics + mysql_metrics + lag_metrics + proxysql_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
