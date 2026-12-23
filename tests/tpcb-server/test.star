# TPC-B on one server, the database chosen at launch.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/servers@v1", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "tpcb", tpcb_fields = "fields")

database = input.choice("database", SERVERS.keys(), default = "postgres-17", facet = "system")
# The question besides the database: what do stored procedures save?
procedures = input.bool("procedures", default = False, facet = "option")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = disk_gb(i.database, i.branches * 0.015), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i.database, on = db, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = [to(chosen, label = "transactions")], extra = server_host(i.database, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, chosen = st.runner.first(), SERVERS[i.database]
    address = chosen.url(st.db.first().ip)

    result = tpcb(ctx, runner, address, chosen.client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_server = test(
    "stroppy/tpcb-server", "1.0.0",
    inputs = [database, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, procedures],
    rules = [rule("!root.procedures || !(root.database in ['picodata', 'ydb', 'pg-noop'])", "no_procedures")],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, procedures], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
