# TPC-DS on a cluster of the Greenplum family: a coordinator and segment hosts.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mpp@v1", "DIALECT", "RELEASES", "client", "mpp", "url", mpp_fields = "fields")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "power_seconds", "qphds", "throughput_seconds", "values", tpcds_fields = "fields")

# The question of this test: how do the queries speed up with the hosts and
# with the segments each of them runs?
hosts = input.int("hosts", min = 1, max = 32, default = 4, facet = "topology")
per_host = input.int("per_host", min = 0, max = 64, default = 0, facet = "topology")

def stand(i, env):
    head     = role("head", disks = [disk("data", need = 40, cls = "ssd", mount = "/data")])
    segments = role("segments", count = i.hosts, disks = [disk("data", need = i.scale_factor * 3 / i.hosts + 20, cls = "ssd", mount = "/data")])
    runner   = role("runner", generator = True)

    cluster = mpp(coordinator = head, segments = segments, release = i.release, per_host = i.per_host, sessions = i.streams)

    return assemble([head, segments, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")])

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    result = benchmark(ctx, runner, url(st.head.first().ip), client, i.scale_factor, i.streams, i.query_timeout, bench, dialect = DIALECT)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_mpp = test(
    "stroppy/tpcds-mpp", "1.0.0",
    inputs = [mpp_fields.release, hosts, per_host, tpcds_fields.scale_factor, tpcds_fields.streams, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds], score = qphds, system = lambda i: {RELEASES[i.release].name: RELEASES[i.release].version},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()])],
    metrics = query_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value())), chart(queries_per_hour.series()))),
)
