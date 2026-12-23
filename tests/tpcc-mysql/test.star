# TPC-C on MySQL: one server, a primary with replicas, or a cluster.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mysql@v1", "client", "mysql", "url", mysql_fields = "fields", mysql_metrics = "metrics")
load("stroppy/proxysql@v1", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

# The questions of this test: what do copies of the data cost, and what does
# a proxy in front of them?
copies = input.choice("copies", ["none", "async", "semi_sync", "group"], default = "none", facet = "option")
proxy  = input.bool("proxy", default = False) # the system names it

def stand(i, env):
    db     = role("db", count = 1 if i.copies == "none" else 3, disks = [disk("data", need = gigabytes(i.warehouses) * 2 + 20, cls = "ssd", mount = "/data")])
    front  = role("front", count = 1 if i.proxy else 0)
    runner = role("runner", generator = True)

    server = mysql(on = db, version = i.version, replication = "async" if i.copies == "none" else i.copies, data = "data", clients = i.vus)
    parts  = [server, proxysql(on = front, target = server, clients = i.vus)] if i.proxy else [server]

    # The transactions go to the last of them: the proxy, or the server itself.
    return assemble([db, front, runner], parts, generator = runner, talks = [to(parts[-1], label = "transactions")], extra = database_host(db))

def system(i):
    out = {"MySQL": i.version}
    if i.proxy:
        out["ProxySQL"] = PROXYSQL
    return out

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    address = url(st.front.first().ip, PROXY) if i.proxy else url(st.db.first().ip)

    load_data(ctx, runner, address, client, i.warehouses, fill)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_mysql = test(
    "stroppy/tpcc-mysql", "1.0.0",
    inputs = [mysql_fields.version, copies, proxy, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc, system = system,
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses], partition = [hw_class()])],
    metrics = transaction_metrics + mysql_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
