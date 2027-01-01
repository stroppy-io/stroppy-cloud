# TPC-H on a CockroachDB cluster. Every node takes clients, two machines with HAProxy spread them, each row is kept three times.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/cockroach@v1", "client", "cockroach", "kernel", "url", cockroach_fields = "fields", cockroach_metrics = "metrics")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "at_once", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields",
     tpch_rules = "rules")

SQL = 26257

nodes = input.choice("nodes", ["3", "5", "7"], default = "3", facet = "option")

def stand(i, env):
    count  = int(i.nodes)
    # Three copies of every row, whatever the number of nodes.
    db     = role("db", count = count, disks = [disk("data", need = i.scale_factor * 2 * 1.5 * 3 / count + 20, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    cluster = cockroach(on = db, version = i.version, data = "data")
    ways    = haproxy(on = entry, target = cluster, port = SQL, check = cluster.healthy)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near    = haproxy(on = runner, target = ways, port = SQL, key = "balancer")

    return assemble([db, entry, runner], [cluster, ways, near], generator = runner, talks = [to(near, label = "queries", local = True)],
                    extra = database_host(db, thp = kernel.thp))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", SQL)

    result = tpch(ctx, runner, address, client, i.scale_factor, i.mode, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_cockroach_cluster = test(
    "stroppy/tpch-cockroach-cluster", "1.0.16",
    inputs = [cockroach_fields.version, nodes, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    rules = tpch_rules,
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds, pass_seconds], score = [qphh, power_seconds, throughput_seconds, pass_seconds],
    system = lambda i: {"CockroachDB": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, nodes], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, nodes], partition = [hw_class()])],
    metrics = query_metrics + cockroach_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
