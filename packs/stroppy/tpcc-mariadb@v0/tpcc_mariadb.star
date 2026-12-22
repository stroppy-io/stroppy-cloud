# TPC-C on MariaDB: one server, a primary with replicas, or a cluster.
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/machine.star", "database_host")
load("stroppy/std@v1/mysql.star", "client", "mariadb", "mariadb_fields", "url")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/proxysql.star", "proxysql", PROXY = "PORT", PROXYSQL = "VERSION")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcc.star", "errors", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

# The questions of this test: what do copies of the data cost, and what does
# a proxy in front of them?
copies = input.choice("copies", ["none", "async", "semi_sync", "galera"], default = "none", facet = "option")
proxy  = input.bool("proxy", default = False) # the system names it

def stand(i, env):
    db     = role("db", count = 1 if i.copies == "none" else 3, disks = [disk("data", need = gigabytes(i.warehouses) * 2 + 20, cls = "ssd", mount = "/data")])
    front  = role("front", count = 1 if i.proxy else 0)
    runner = role("runner", generator = True)

    server = mariadb(on = db, version = i.version, replication = "async" if i.copies == "none" else i.copies, data = "data", clients = i.vus)
    parts  = [server, proxysql(on = front, target = server, clients = i.vus)] if i.proxy else [server]

    # The transactions go to the last of them: the proxy, or the server itself.
    return assemble([db, front, runner], parts, generator = runner, talks = [to(parts[-1], label = "transactions")], extra = database_host(db))

def system(i):
    out = {"MariaDB": i.version}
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

tpcc_mariadb = test(
    "tpcc_mariadb",
    inputs = [mariadb_fields.version, copies, proxy, tpcc_fields.warehouses, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, errors], score = tpmc, system = system,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(errors.value())), chart(tpmc.series()))),
)
