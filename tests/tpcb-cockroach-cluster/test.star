# TPC-B on a CockroachDB cluster. Every node takes clients, two machines with HAProxy spread them, each row is kept three times.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/cockroach@v1", "client", "cockroach", "kernel", "url", cockroach_fields = "fields", cockroach_metrics = "metrics")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

SQL = 26257

nodes = input.choice("nodes", ["3", "5", "7"], default = "3", facet = "option")

def stand(i, env):
    count  = int(i.nodes)
    # Three copies of every row, whatever the number of nodes.
    db     = role("db", count = count, disks = [disk("data", need = gigabytes(i.branches) * 1.5 * 3 / count + 20, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    cluster = cockroach(on = db, version = i.version, data = "data")
    ways    = haproxy(on = entry, target = cluster, port = SQL, check = cluster.healthy)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near    = haproxy(on = runner, target = ways, port = SQL, key = "balancer")

    return assemble([db, entry, runner], [cluster, ways, near], generator = runner, talks = [to(near, label = "transactions", local = True)],
                    extra = database_host(db, thp = kernel.thp))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", SQL)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_cockroach_cluster = test(
    "stroppy/tpcb-cockroach-cluster", "1.0.12",
    inputs = [cockroach_fields.version, nodes, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"CockroachDB": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures, nodes], partition = [hw_class()])],
    metrics = transaction_metrics + cockroach_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
