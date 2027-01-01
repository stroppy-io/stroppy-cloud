# TPC-H on a Picodata cluster. Three shards, each kept as many times as asked; with three copies a commit waits for two of them. Three small machines keep the cluster's state, two with HAProxy spread the clients.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/picodata@v1", "client", "instances_for", "picodata", "url", picodata_fields = "fields", picodata_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "pass_seconds", "tpch", "values", tpch_fields = "fields")

SQL = 4327

# How many machines keep every row.
copies = input.int("copies", min = 1, max = 3, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3 * i.copies, disks = [disk("data", need = i.scale_factor * 2 * 2 / 3 + 20, cls = "ssd", mount = "/data")])
    # They keep the cluster's own state: a loaded data node would be late with it.
    voters = role("voters", count = 3, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    cluster = picodata(on = db, version = i.version, copies = i.copies, data = "data", clients = 40, instances = instances_for(env.machine("db")),
                       voters = voters)
    ways    = haproxy(on = entry, target = cluster, port = SQL)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near    = haproxy(on = runner, target = ways, port = SQL, key = "balancer")

    return assemble([db, voters, entry, runner], [cluster, ways, near], generator = runner, talks = [to(near, label = "queries", local = True)],
                    extra = database_host(db))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", SQL)

    result = tpch(ctx, runner, address, client, i.scale_factor, "pass", i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_picodata_cluster = test(
    "stroppy/tpch-picodata-cluster", "1.0.12",
    inputs = [picodata_fields.version, copies, tpch_fields.scale_factor, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [pass_seconds, queries_per_hour], score = pass_seconds,
    system = lambda i: {"Picodata": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, copies], partition = [hw_class()])],
    metrics = query_metrics + picodata_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
