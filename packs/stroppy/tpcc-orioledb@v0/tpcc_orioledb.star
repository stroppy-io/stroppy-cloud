# TPC-C on PostgreSQL whose tables OrioleDB keeps: one server.
load("@stand", "disk", "role")
load("@test", "file", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/machine.star", "database_host")
load("stroppy/std@v1/orioledb.star", "DISK_FACTOR", "client", "orioledb", "url", orioledb_fields = "fields")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcc.star", "errors", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.warehouses) * DISK_FACTOR + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = orioledb(on = db, version = i.version, data = "data", clients = i.vus)

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")], extra = database_host(db))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    address = url(st.db.first().ip)

    load_data(ctx, runner, address, client, i.warehouses, fill)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_orioledb = test(
    "tpcc_orioledb",
    inputs = [orioledb_fields.version, tpcc_fields.warehouses, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, errors], score = tpmc, system = lambda i: {"OrioleDB": i.version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(errors.value())), chart(tpmc.series()))),
)
