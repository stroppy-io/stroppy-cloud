# TPC-B on one server, the database chosen at launch.
load("@stand", "disk", "role")
load("@test", "file", "input", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/servers.star", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/scripts.star", "tpcb", "qps", "tps", "values", script_fields = "fields")
load("stroppy/std@v1/tpcc.star", "errors", tpcc_fields = "fields")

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
    "tpcb_server",
    inputs = [database, script_fields.branches, tpcc_fields.vus, tpcc_fields.duration, procedures],
    rules = [rule("!root.procedures || !(root.database in ['picodata', 'ydb', 'pg-noop'])", "no_procedures")],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, errors], score = tps, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(errors.value())), chart(tps.series()))),
)
