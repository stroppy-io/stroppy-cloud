# TPC-C on a CockroachDB cluster: every node takes clients, HAProxy spreads them.
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/cockroach.star", "client", "cockroach", "url", cockroach_fields = "fields")
load("stroppy/std@v1/haproxy.star", "haproxy", HAPROXY = "VERSION")
load("stroppy/std@v1/machine.star", "database_host")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcc.star", "errors", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

SQL = 26257

# The question of this test: what does another pair of nodes add?
nodes = input.choice("nodes", ["1", "3", "5", "7"], default = "3", facet = "option")

def stand(i, env):
    count  = int(i.nodes)
    copies = 3 if count >= 3 else 1
    db     = role("db", count = count, disks = [disk("data", need = gigabytes(i.warehouses) * copies / count + 20, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    cluster = cockroach(on = db, version = i.version, data = "data")
    entry   = haproxy(on = front, target = cluster, port = SQL, check = cluster.healthy)

    return assemble([db, front, runner], [cluster, entry], generator = runner, talks = [to(entry, label = "transactions")], extra = database_host(db))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    address = url(st.haproxy.first().ip, SQL)

    load_data(ctx, runner, address, client, i.warehouses, fill)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_cockroach = test(
    "tpcc_cockroach",
    inputs = [cockroach_fields.version, nodes, tpcc_fields.warehouses, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, errors], score = tpmc, system = lambda i: {"CockroachDB": i.version, "HAProxy": HAPROXY},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(errors.value())), chart(tpmc.series()))),
)
