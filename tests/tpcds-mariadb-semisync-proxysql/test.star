# TPC-DS on MariaDB with semi-synchronous replicas behind ProxySQL. A primary and two replicas: a commit waits until a replica has the transaction. ProxySQL stands in front and sends the load to the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mariadb@v1", "DIALECT", "client", "lag_metrics", "mariadb", "url", mariadb_fields = "fields", mariadb_metrics = "metrics")
load("stroppy/proxysql@v1", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION", proxysql_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "one_pass", "pass_seconds", "power_seconds", "qphds", "throughput_seconds", "values",
     tpcds_fields = "fields")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = i.scale_factor * 2 * 2 + 20, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    server = mariadb(on = db, version = i.version, replication = "semi_sync", data = "data", clients = i.streams + 20, queries = i.streams if i.whole else 1)
    proxy  = proxysql(on = front, target = server, clients = i.streams + 20)

    return assemble([db, front, runner], [server, proxy], generator = runner, talks = [to(proxy, label = "queries")],
                    extra = database_host(db))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.front.first().ip, PROXY)

    if i.whole:
        result = benchmark(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, bench, dialect = DIALECT)
    else:
        result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench, dialect = DIALECT)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_mariadb_semisync_proxysql = test(
    "stroppy/tpcds-mariadb-semisync-proxysql", "1.0.11",
    inputs = [mariadb_fields.version, tpcds_fields.scale_factor, tpcds_fields.streams, tpcds_fields.whole, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds], score = [qphds, power_seconds, pass_seconds],
    system = lambda i: {"MariaDB": i.version, "ProxySQL": PROXYSQL},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor], partition = [hw_class()])],
    metrics = query_metrics + mariadb_metrics + lag_metrics + proxysql_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
