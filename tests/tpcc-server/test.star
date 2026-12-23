# TPC-C on one server, the database chosen at launch. Not on pg-noop: stroppy
# reads back a record of its load, which a server that stores nothing lacks.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/servers@v1", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

database = input.choice("database", [name for name in SERVERS if name != "pg-noop"], default = "postgres-17", facet = "system")
# The question besides the database: what do stored procedures save?
procedures = input.bool("procedures", default = False, facet = "option")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = disk_gb(i.database, gigabytes(i.warehouses)), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i.database, on = db, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = [to(chosen, label = "transactions")], extra = server_host(i.database, db, chosen))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, chosen = st.runner.first(), SERVERS[i.database]
    address = chosen.url(st.db.first().ip)

    load_data(ctx, runner, address, chosen.client, i.warehouses, fill, procedures = i.procedures)
    result = measure_rate(ctx, runner, address, chosen.client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_server = test(
    "stroppy/tpcc-server", "1.0.0",
    inputs = [database, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration, procedures],
    rules = [rule("!root.procedures || !(root.database in ['picodata', 'ydb'])", "no_procedures")],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, procedures], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
