# TPC-H on MariaDB with Galera behind ProxySQL. Three servers certify every transaction together, the load goes to one of them. Two machines with ProxySQL stand in front and send the load to the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/haproxy@v1", "haproxy", haproxy_metrics = "metrics")
load("stroppy/mariadb@v1", "client", "galera_metrics", "mariadb", "url", mariadb_fields = "fields", mariadb_metrics = "metrics")
load("stroppy/proxysql@v1", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION", proxysql_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "at_once", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields",
     tpch_rules = "rules")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = i.scale_factor * 2 * 2 + 20, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    server = mariadb(on = db, version = i.version, replication = "galera", data = "data", clients = 40, queries = at_once(i.scale_factor, i.mode))
    proxy  = proxysql(on = entry, target = server, clients = 40)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near   = haproxy(on = runner, target = proxy, port = PROXY, key = "balancer")

    return assemble([db, entry, runner], [server, proxy, near], generator = runner, talks = [to(near, label = "queries", local = True)],
                    extra = database_host(db))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", PROXY)

    result = tpch(ctx, runner, address, client, i.scale_factor, i.mode, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_mariadb_galera_proxysql = test(
    "stroppy/tpch-mariadb-galera-proxysql", "1.0.13",
    inputs = [mariadb_fields.version, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    rules = tpch_rules,
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds, pass_seconds], score = [qphh, power_seconds, throughput_seconds, pass_seconds],
    system = lambda i: {"MariaDB": i.version, "ProxySQL": PROXYSQL},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode], partition = [hw_class()])],
    metrics = query_metrics + mariadb_metrics + galera_metrics + proxysql_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
