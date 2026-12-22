# TPC-C on YDB: storage nodes keep the data, database nodes run the queries.
load("@stand", "disk", "role")
load("@test", "file", "input", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/machine.star", "database_host")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/ydb.star", "client", "kernel", "url", "ydb", ydb_fields = "fields")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcc.star", "errors", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

# The question of this test: what does erasure coding cost?
erasure = input.choice("erasure", ["none", "block-4-2"], default = "none", facet = "option")

def stand(i, env):
    count   = 8 if i.erasure == "block-4-2" else 1
    need    = gigabytes(i.warehouses) * (1.5 if count > 1 else 1) / count
    storage = role("storage", count = count, disks = [disk("data", need = (need if need > 80 else 80) + 30, cls = "ssd", mount = "/data")])
    compute = role("compute", disks = [disk("data", need = 30, cls = "ssd", mount = "/data")])
    runner  = role("runner", generator = True)

    cluster = ydb(storage = storage, compute = compute, version = i.version, erasure = i.erasure)
    prepare = [item for r in [storage, compute] for item in database_host(r, thp = kernel.thp, sysctl = kernel.sysctl)]

    return assemble([storage, compute, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")], extra = prepare)

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    address = url(st.ydb.first().ip)

    load_data(ctx, runner, address, client, i.warehouses, fill)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_ydb = test(
    "tpcc_ydb",
    inputs = [ydb_fields.version, erasure, tpcc_fields.warehouses, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, errors], score = tpmc, system = lambda i: {"YDB": i.version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(errors.value())), chart(tpmc.series()))),
)
