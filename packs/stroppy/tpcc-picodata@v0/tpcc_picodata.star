# TPC-C on a Picodata cluster, an instance per machine, HAProxy in front.
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/haproxy.star", "haproxy", HAPROXY = "VERSION")
load("stroppy/std@v1/machine.star", "database_host")
load("stroppy/std@v1/picodata.star", "client", "picodata", "url", picodata_fields = "fields")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcc.star", "errors", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

SQL = 4327

# The question of this test: what does a second and a third copy cost?
copies = input.int("copies", min = 1, max = 3, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3 * i.copies, disks = [disk("data", need = gigabytes(i.warehouses) + 20, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    cluster = picodata(on = db, version = i.version, copies = i.copies, data = "data", clients = i.vus)
    entry   = haproxy(on = front, target = cluster, port = SQL)

    return assemble([db, front, runner], [cluster, entry], generator = runner, talks = [to(entry, label = "transactions")], extra = database_host(db))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    address = url(st.haproxy.first().ip, SQL)

    load_data(ctx, runner, address, client, i.warehouses, fill)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_picodata = test(
    "tpcc_picodata",
    inputs = [picodata_fields.version, copies, tpcc_fields.warehouses, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, errors], score = tpmc, system = lambda i: {"Picodata": i.version, "HAProxy": HAPROXY},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(errors.value())), chart(tpmc.series()))),
)
