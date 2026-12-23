# TPC-B on one server, the database chosen at launch. Not without a database:
# a transaction reads the balance it wrote.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/servers@v1", "SERVERS", "brought", "disk_gb", "machines", "reach", "server", "server_host", "speaks", "system_of", "talks_to")
load("stroppy/std@v1", "assemble")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "tpcb", tpcb_fields = "fields")

database = input.choice("database", [name for name in SERVERS if name != "noop"], default = "postgres-17", facet = "system")
# The question besides the database: what do stored procedures save?
procedures = input.bool("procedures", default = False, facet = "option")

def stand(i, env):
    db     = role("db", count = machines(i), disks = [disk("data", need = disk_gb(i.database, i.branches * 0.015), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i, on = db, runner = runner, data = "data", clients = i.vus)

    return assemble([db, runner], [chosen], generator = runner, talks = talks_to(chosen, "transactions"),
                    extra = server_host(i, db, chosen))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, base = st.runner.first(), reach(i, st.db)

    result = tpcb(ctx, runner, base.url, base.client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_server = test(
    "stroppy/tpcb-server", "1.0.0",
    inputs = [database, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, procedures] + brought(),
    rules = [rule("!root.procedures || !" + speaks(["picodata", "ydb", "pg-noop"]), "no_procedures")],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps, system = system_of,
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, procedures], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
