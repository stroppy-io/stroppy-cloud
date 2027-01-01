# TPC-B on WarehousePG with mirrors. Two coordinators and segment hosts, a mirror of every segment on another host.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mpp@v1", "client_of", "mirror_metrics", "mpp", "url", mpp_fields = "fields_of", mpp_metrics = "metrics")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

fields = mpp_fields("warehousepg")
hosts = input.int("hosts", min = 2, max = 32, default = 2, facet = "option")

def stand(i, env):
    # A coordinator keeps no tables, but its logs and catalogue grow with them.
    head     = role("head", disks = [disk("data", need = gigabytes(i.branches) * 0.1 + 20, cls = "ssd", mount = "/data")])
    spare    = role("spare", disks = [disk("data", need = gigabytes(i.branches) * 0.1 + 20, cls = "ssd", mount = "/data")])
    segments = role("segments", count = i.hosts, disks = [disk("data", need = gigabytes(i.branches) * 6 / i.hosts + 20, cls = "ssd", mount = "/data")])
    runner   = role("runner", generator = True)

    cluster = mpp(coordinator = head, segments = segments, standby = spare, engine = "warehousepg", version = i.version, clients = i.vus)

    return assemble([head, spare, segments, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")])

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.head.first().ip)
    client = client_of("warehousepg", i.version)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_warehousepg_mirrors = test(
    "stroppy/tpcb-warehousepg-mirrors", "1.0.11",
    inputs = [fields.version, hosts, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"WarehousePG": i.version},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures, hosts], partition = [hw_class()])],
    metrics = transaction_metrics + mpp_metrics + mirror_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
