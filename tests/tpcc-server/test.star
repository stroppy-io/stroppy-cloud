# TPC-C on one server, the database chosen at launch. Not on pg-noop: stroppy
# reads back a record of its load, which a server that stores nothing lacks.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/servers@v1", "SERVERS", "brought", "disk_gb", "machines", "reach", "server", "server_host", "speaks", "system_of", "talks_to")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

database = input.choice("database", [name for name in SERVERS if name not in ["pg-noop", "noop"]], default = "postgres-17", facet = "system")
# The question besides the database: what do stored procedures save?
procedures = input.bool("procedures", default = False, facet = "option")

def stand(i, env):
    db     = role("db", count = machines(i), disks = [disk("data", need = disk_gb(i.database, gigabytes(i.warehouses)), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i, on = db, runner = runner, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = talks_to(chosen, "transactions"),
                    extra = server_host(i, db, chosen))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, base = st.runner.first(), reach(i, st.db)

    load_data(ctx, runner, base.url, base.client, i.warehouses, fill, procedures = i.procedures)
    result = measure_rate(ctx, runner, base.url, base.client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_server = test(
    "stroppy/tpcc-server", "1.0.0",
    inputs = [database, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration, procedures] + brought(),
    rules = [rule("!root.procedures || !" + speaks(["picodata", "ydb"]), "no_procedures")],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc, system = system_of,
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, procedures], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
