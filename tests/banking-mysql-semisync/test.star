# Banking on MySQL with semi-synchronous replicas. A primary and two replicas: a commit waits until a replica has the transaction.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/banking@v1", "banking", banking_fields = "fields")
load("stroppy/mysql@v1", "client", "lag_metrics", "mysql", "url", mysql_fields = "fields", mysql_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

# How many replicas a commit waits for.
acks = input.int("acks", min = 1, max = 2, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = i.accounts * 0.0000001 * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = mysql(on = db, version = i.version, replication = "semi_sync", acks = i.acks, data = "data", clients = i.vus)

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.db.first().ip)

    result = banking(ctx, runner, address, client, i.accounts, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

banking_mysql_semisync = test(
    "stroppy/banking-mysql-semisync", "1.0.10",
    inputs = [mysql_fields.version, acks, banking_fields.accounts, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"MySQL": i.version},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [banking_fields.accounts, acks], partition = [hw_class()])],
    metrics = transaction_metrics + mysql_metrics + lag_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
