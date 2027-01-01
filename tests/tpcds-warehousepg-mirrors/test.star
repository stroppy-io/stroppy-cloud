# TPC-DS on WarehousePG with mirrors. Two coordinators and segment hosts, a mirror of every segment on another host.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mpp@v1", "DIALECT", "client", "mirror_metrics", "mpp", "url", mpp_fields = "fields_of", mpp_metrics = "metrics")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "one_pass", "pass_seconds", "power_seconds", "qphds", "throughput_seconds", "values",
     tpcds_fields = "fields")

fields = mpp_fields("warehousepg")
hosts = input.int("hosts", min = 2, max = 32, default = 2, facet = "option")

def stand(i, env):
    # A coordinator keeps no tables, but its logs and catalogue grow with them.
    head     = role("head", disks = [disk("data", need = i.scale_factor * 0.1 + 20, cls = "ssd", mount = "/data")])
    spare    = role("spare", disks = [disk("data", need = i.scale_factor * 0.1 + 20, cls = "ssd", mount = "/data")])
    segments = role("segments", count = i.hosts, disks = [disk("data", need = i.scale_factor * 2 * 2.5 / i.hosts + 20, cls = "ssd", mount = "/data")])
    runner   = role("runner", generator = True)

    cluster = mpp(coordinator = head, segments = segments, standby = spare, engine = "warehousepg", version = i.version, queries = i.streams if i.whole else 1)

    return assemble([head, spare, segments, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")])

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.head.first().ip)

    if i.whole:
        result = benchmark(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, bench, dialect = DIALECT)
    else:
        result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench, dialect = DIALECT)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_warehousepg_mirrors = test(
    "stroppy/tpcds-warehousepg-mirrors", "1.0.16",
    inputs = [fields.version, hosts, tpcds_fields.scale_factor, tpcds_fields.streams, tpcds_fields.whole, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds], score = [qphds, power_seconds, pass_seconds],
    system = lambda i: {"WarehousePG": i.version},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams, hosts], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, hosts], partition = [hw_class()])],
    metrics = query_metrics + mpp_metrics + mirror_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
