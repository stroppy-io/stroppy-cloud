# TPC-H on Picodata. One machine.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/picodata@v1", "client", "instances_for", "picodata", "url", picodata_fields = "fields", picodata_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "pass_seconds", "tpch", "values", tpch_fields = "fields")

SQL = 4300 # the instances take 4327 and the ports after it

def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.scale_factor * 2 * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    cluster = picodata(on = db, version = i.version, data = "data", clients = 40, instances = instances_for(env.machine("db")))
    # A machine keeps several instances: the proxy beside them spreads the clients.
    entry   = haproxy(on = db, target = cluster, port = SQL)

    return assemble([db, runner], [cluster, entry], generator = runner, talks = [to(entry, label = "queries")],
                    extra = database_host(db))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.haproxy.first().ip, SQL)

    result = tpch(ctx, runner, address, client, i.scale_factor, "pass", i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_picodata = test(
    "stroppy/tpch-picodata", "1.0.12",
    inputs = [picodata_fields.version, tpch_fields.scale_factor, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [pass_seconds, queries_per_hour], score = pass_seconds,
    system = lambda i: {"Picodata": i.version, "HAProxy": HAPROXY},
    ranks = [rank("best", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor], partition = [hw_class()])],
    metrics = query_metrics + picodata_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
