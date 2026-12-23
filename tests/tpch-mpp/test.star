# TPC-H on a cluster of the Greenplum family: a coordinator and segment hosts.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mpp@v1", "DIALECT", "RELEASES", "client", "mpp", "url", mpp_fields = "fields")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields")

# The question of this test: how do the queries speed up with the hosts?
hosts = input.int("hosts", min = 1, max = 32, default = 2, facet = "topology")

def stand(i, env):
    head     = role("head", disks = [disk("data", need = 20, cls = "ssd", mount = "/data")])
    segments = role("segments", count = i.hosts, disks = [disk("data", need = i.scale_factor * 3 / i.hosts + 20, cls = "ssd", mount = "/data")])
    runner   = role("runner", generator = True)

    cluster = mpp(coordinator = head, segments = segments, release = i.release)

    return assemble([head, segments, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")])

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    result = tpch(ctx, runner, url(st.head.first().ip), client, i.scale_factor, i.mode, i.query_timeout, bench, dialect = DIALECT)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_mpp = test(
    "stroppy/tpch-mpp", "1.0.0",
    inputs = [mpp_fields.release, hosts, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds], score = qphh, system = lambda i: {RELEASES[i.release].name: RELEASES[i.release].version},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode], partition = [hw_class()])],
    metrics = query_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value())), chart(queries_per_hour.series()))),
)
