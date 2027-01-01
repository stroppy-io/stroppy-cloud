# TPC-DS on YDB with erasure coding block-4-2. Any two of the machines that keep the data may be lost.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "one_pass", "pass_seconds", "power_seconds", "qphds", "throughput_seconds", "values", tpcds_fields = "fields")
load("stroppy/ydb@v1", "client", "kernel", "url", "ydb", ydb_fields = "fields", ydb_metrics = "metrics")

# Ten, as the vendor advises: with eight a lost one has nowhere to be rebuilt.
storage_nodes = input.int("storage", min = 8, max = 32, default = 10, facet = "option")
# How many machines run the queries.
compute_nodes = input.int("compute", min = 1, max = 64, default = 3, facet = "option")

def stand(i, env):
    size    = i.scale_factor * 2 * 1.5 * 1.5 / i.storage
    # A storage file is no smaller than 80 GB.
    storage = role("storage", count = i.storage, disks = [disk("data", need = (size if size > 80 else 80) + 10, cls = "ssd", mount = "/data")])
    compute = role("compute", count = i.compute, disks = [disk("data", need = 30, cls = "ssd", mount = "/data")])
    runner  = role("runner", generator = True)

    cluster = ydb(storage = storage, compute = compute, version = i.version, erasure = "block-4-2", queries = i.streams if i.whole else 1,
                  # Each puts a part on eight nodes: as many groups as nodes load every disk alike.
                  groups = i.storage)
    prepare = [item for one in [storage, compute] for item in database_host(one, thp = kernel.thp, sysctl = kernel.sysctl)]

    return assemble([storage, compute, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")],
                    extra = prepare)

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.ydb.first().ip)

    if i.whole:
        result = benchmark(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, bench)
    else:
        result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_ydb_block = test(
    "stroppy/tpcds-ydb-block", "1.0.12",
    inputs = [ydb_fields.version, storage_nodes, compute_nodes, tpcds_fields.scale_factor, tpcds_fields.streams, tpcds_fields.whole, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds], score = [qphds, power_seconds, pass_seconds],
    system = lambda i: {"YDB": i.version},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams, storage_nodes, compute_nodes], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, storage_nodes, compute_nodes], partition = [hw_class()])],
    metrics = query_metrics + ydb_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
