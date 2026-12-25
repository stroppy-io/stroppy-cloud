# Banking on a Picodata cluster. Three shards, each kept as many times as asked, behind HAProxy.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/banking@v1", "banking", banking_fields = "fields")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/picodata@v1", "client", "instances_for", "picodata", "url", picodata_fields = "fields", picodata_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

SQL = 4327

# How many machines keep every row.
copies = input.int("copies", min = 1, max = 3, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3 * i.copies, disks = [disk("data", need = i.accounts * 0.0000001 * 2 / 3 + 20, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    cluster = picodata(on = db, version = i.version, copies = i.copies, data = "data", clients = i.vus, instances = instances_for(env.machine("db")))
    entry   = haproxy(on = front, target = cluster, port = SQL)

    return assemble([db, front, runner], [cluster, entry], generator = runner, talks = [to(entry, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.haproxy.first().ip, SQL)

    result = banking(ctx, runner, address, client, i.accounts, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

banking_picodata_cluster = test(
    "stroppy/banking-picodata-cluster", "1.0.1",
    inputs = [picodata_fields.version, copies, banking_fields.accounts, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"Picodata": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [banking_fields.accounts, copies], partition = [hw_class()])],
    metrics = transaction_metrics + picodata_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
