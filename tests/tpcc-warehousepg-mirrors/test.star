# TPC-C on WarehousePG with mirrors. Two coordinators and segment hosts, a mirror of every segment on another host.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/mpp@v1", "client_of", "mirror_metrics", "mpp", "url", mpp_fields = "fields_of", mpp_metrics = "metrics")
load("stroppy/std@v1", "assemble", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

fields = mpp_fields("warehousepg")
hosts = input.int("hosts", min = 2, max = 32, default = 2, facet = "option")

def stand(i, env):
    # A coordinator keeps no tables, but its logs and catalogue grow with them.
    head     = role("head", disks = [disk("data", need = gigabytes(i.warehouses) * 0.1 + 20, cls = "ssd", mount = "/data")])
    spare    = role("spare", disks = [disk("data", need = gigabytes(i.warehouses) * 0.1 + 20, cls = "ssd", mount = "/data")])
    segments = role("segments", count = i.hosts, disks = [disk("data", need = gigabytes(i.warehouses) * 6 / i.hosts + 20, cls = "ssd", mount = "/data")])
    runner   = role("runner", generator = True)

    cluster = mpp(coordinator = head, segments = segments, standby = spare, engine = "warehousepg", version = i.version, clients = i.vus)

    return assemble([head, spare, segments, runner], [cluster], generator = runner, talks = [to(cluster, label = "transactions")])

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.head.first().ip)
    client = client_of("warehousepg", i.version)

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_warehousepg_mirrors = test(
    "stroppy/tpcc-warehousepg-mirrors", "1.0.16",
    inputs = [fields.version, hosts, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {"WarehousePG": i.version},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures, hosts], partition = [hw_class()])],
    metrics = transaction_metrics + mpp_metrics + mirror_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
