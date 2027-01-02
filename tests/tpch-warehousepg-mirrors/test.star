# TPC-H on WarehousePG with mirrors. Two coordinators and segment hosts, a mirror of every segment on another host.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mpp@v1", "DIALECT", "client", "mirror_metrics", "mpp", "url", mpp_fields = "fields_of", mpp_metrics = "metrics")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "at_once", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields",
     tpch_rules = "rules")

fields = mpp_fields("warehousepg")
hosts = input.int("hosts", min = 2, max = 32, default = 2, facet = "option")

def stand(i, env):
    # A coordinator keeps no tables, but its logs and catalogue grow with them.
    head     = role("head", disks = [disk("data", need = i.scale_factor * 0.1 + 20, cls = "ssd", mount = "/data")])
    spare    = role("spare", disks = [disk("data", need = i.scale_factor * 0.1 + 20, cls = "ssd", mount = "/data")])
    segments = role("segments", count = i.hosts, disks = [disk("data", need = i.scale_factor * 2 * 2.5 / i.hosts + 20, cls = "ssd", mount = "/data")])
    runner   = role("runner", generator = True)

    cluster = mpp(coordinator = head, segments = segments, standby = spare, engine = "warehousepg", version = i.version, queries = at_once(i.scale_factor, i.mode))

    return assemble([head, spare, segments, runner], [cluster], generator = runner, talks = [to(cluster, label = "queries")])

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.head.first().ip)

    result = tpch(ctx, runner, address, client, i.scale_factor, i.mode, i.query_timeout, bench, dialect = DIALECT)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_warehousepg_mirrors = test(
    "stroppy/tpch-warehousepg-mirrors", "1.0.17",
    inputs = [fields.version, hosts, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    rules = tpch_rules,
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds, pass_seconds], score = [qphh, power_seconds, throughput_seconds, pass_seconds],
    system = lambda i: {"WarehousePG": i.version},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, hosts], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, hosts], partition = [hw_class()])],
    metrics = query_metrics + mpp_metrics + mirror_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
