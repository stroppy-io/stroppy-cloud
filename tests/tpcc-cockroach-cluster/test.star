# TPC-C on a CockroachDB cluster. Every node takes clients, two machines with HAProxy spread them, each row is kept three times.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/cockroach@v1", "client", "cockroach", "kernel", "url", cockroach_fields = "fields", cockroach_metrics = "metrics")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

SQL = 26257

nodes = input.choice("nodes", ["3", "5", "7"], default = "3", facet = "option")

def stand(i, env):
    count  = int(i.nodes)
    # Three copies of every row, whatever the number of nodes.
    db     = role("db", count = count, disks = [disk("data", need = gigabytes(i.warehouses) * 1.5 * 3 / count + 20, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    cluster = cockroach(on = db, version = i.version, data = "data")
    ways    = haproxy(on = entry, target = cluster, port = SQL, check = cluster.healthy)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near    = haproxy(on = runner, target = ways, port = SQL, key = "balancer")

    return assemble([db, entry, runner], [cluster, ways, near], generator = runner, talks = [to(near, label = "transactions", local = True)],
                    extra = database_host(db, thp = kernel.thp))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", SQL)

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_cockroach_cluster = test(
    "stroppy/tpcc-cockroach-cluster", "1.0.14",
    inputs = [cockroach_fields.version, nodes, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"CockroachDB": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures, nodes], partition = [hw_class()])],
    metrics = transaction_metrics + cockroach_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
