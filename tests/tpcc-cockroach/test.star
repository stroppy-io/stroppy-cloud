# TPC-C on a CockroachDB cluster: every node takes clients, HAProxy spreads them.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/cockroach@v1", "kernel", "client", "cockroach", "url", cockroach_fields = "fields", cockroach_metrics = "metrics")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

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

    return assemble([db, front, runner], [cluster, entry], generator = runner, talks = [to(entry, label = "transactions")], extra = database_host(db, thp = kernel.thp))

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
    "stroppy/tpcc-cockroach", "1.0.0",
    inputs = [cockroach_fields.version, nodes, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc, system = lambda i: {"CockroachDB": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses], partition = [hw_class()])],
    metrics = transaction_metrics + cockroach_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
