# TPC-C on a Picodata cluster. Three shards, each kept as many times as asked. Three small machines keep the cluster's state, two with HAProxy spread the clients.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/picodata@v1", "client", "instances_for", "picodata", "url", picodata_fields = "fields", picodata_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

SQL = 4327

# How many machines keep every row.
copies = input.int("copies", min = 1, max = 3, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3 * i.copies, disks = [disk("data", need = gigabytes(i.warehouses) * 2 / 3 + 20, cls = "ssd", mount = "/data")])
    # They keep the cluster's own state: a loaded data node would be late with it.
    voters = role("voters", count = 3, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    cluster = picodata(on = db, version = i.version, copies = i.copies, data = "data", clients = i.vus, instances = instances_for(env.machine("db")),
                       voters = voters)
    ways    = haproxy(on = entry, target = cluster, port = SQL)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near    = haproxy(on = runner, target = ways, port = SQL, key = "balancer")

    return assemble([db, voters, entry, runner], [cluster, ways, near], generator = runner, talks = [to(near, label = "transactions", local = True)],
                    extra = database_host(db))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", SQL)

    load_data(ctx, runner, address, client, i.warehouses, fill, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_picodata_cluster = test(
    "stroppy/tpcc-picodata-cluster", "1.0.13",
    inputs = [picodata_fields.version, copies, tpcc_fields.warehouses, tpcc_fields.paced_terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"Picodata": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.paced_terminals, copies], partition = [hw_class()])],
    metrics = transaction_metrics + picodata_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
