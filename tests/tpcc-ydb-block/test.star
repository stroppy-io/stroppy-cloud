# TPC-C on YDB with erasure coding block-4-2. Eight storage machines at the least, any two may be lost.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")
load("stroppy/ydb@v1", "client", "kernel", "url", "ydb", ydb_fields = "fields", ydb_metrics = "metrics")

# Ten, as the vendor advises: with eight a lost one has nowhere to be rebuilt.
storage_nodes = input.int("storage", min = 8, max = 32, default = 10, facet = "option")
# How many machines run the queries.
compute_nodes = input.int("compute", min = 1, max = 64, default = 3, facet = "option")

def stand(i, env):
    size    = gigabytes(i.warehouses) * 1.5 * 1.5 / i.storage
    # A storage file is no smaller than 80 GB.
    storage = role("storage", count = i.storage, disks = [disk("data", need = (size if size > 80 else 80) + 10, cls = "ssd", mount = "/data")])
    compute = role("compute", count = i.compute, disks = [disk("data", need = 30, cls = "ssd", mount = "/data")])
    runner  = role("runner", generator = True)

    cluster = ydb(storage = storage, compute = compute, version = i.version, erasure = "block-4-2",
                  # Each puts a part on eight nodes: as many groups as nodes load every disk alike.
                  groups = i.storage)
    prepare = [item for one in [storage, compute] for item in database_host(one, thp = kernel.thp, sysctl = kernel.sysctl)]

    return assemble([storage, compute, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")],
                    extra = prepare)

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.ydb.first().ip)

    load_data(ctx, runner, address, client, i.warehouses, fill, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_ydb_block = test(
    "stroppy/tpcc-ydb-block", "1.0.11",
    inputs = [ydb_fields.version, storage_nodes, compute_nodes, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"YDB": i.version},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, storage_nodes, compute_nodes], partition = [hw_class()])],
    metrics = transaction_metrics + ydb_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
