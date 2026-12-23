# TPC-DS on YDB with mirror-3-dc. Nine storage machines by threes over data centres, every row kept three times.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "one_pass", "pass_seconds", "values", tpcds_fields = "fields")
load("stroppy/ydb@v1", "client", "kernel", "url", "ydb", ydb_fields = "fields", ydb_metrics = "metrics")

# How many machines run the queries.
compute_nodes = input.int("compute", min = 1, max = 64, default = 3, facet = "option")

def stand(i, env):
    size    = i.scale_factor * 2 * 1.5 * 3 / 9
    # A storage file is no smaller than 80 GB.
    storage = role("storage", count = 9, disks = [disk("data", need = (size if size > 80 else 80) + 10, cls = "ssd", mount = "/data")])
    compute = role("compute", count = i.compute, disks = [disk("data", need = 30, cls = "ssd", mount = "/data")])
    runner  = role("runner", generator = True)

    cluster = ydb(storage = storage, compute = compute, version = i.version, erasure = "mirror-3-dc", queries = 1)
    prepare = [item for one in [storage, compute] for item in database_host(one, thp = kernel.thp, sysctl = kernel.sysctl)]

    return assemble([storage, compute, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")],
                    extra = prepare)

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.ydb.first().ip)

    result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_ydb_mirror = test(
    "stroppy/tpcds-ydb-mirror", "1.0.0",
    inputs = [ydb_fields.version, compute_nodes, tpcds_fields.scale_factor, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [pass_seconds, queries_per_hour], score = pass_seconds,
    system = lambda i: {"YDB": i.version},
    ranks = [rank("best", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, compute_nodes], partition = [hw_class()])],
    metrics = query_metrics + ydb_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
