# TPC-H on a database from your image. One container of the image you give.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/own-image@v1", "own_image", "own_url", image_fields = "fields")
load("stroppy/protocols@v1", "CLIENTS", "NAMES")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpch@v1", "at_once", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields",
     tpch_rules = "rules")

image = image_fields()
# What the database speaks: stroppy has a driver for each.
protocol = input.choice("protocol", ["postgres", "mysql", "cockroach"], default = "postgres", facet = "system")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.scale_factor * 2 * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = own_image(on = db, protocol = i.protocol, i = i, data = "data")

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "queries")],
                    extra = database_host(db))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), own_url(i.protocol, i, st.db.first().ip)
    client = CLIENTS[i.protocol]

    result = tpch(ctx, runner, address, client, i.scale_factor, i.mode, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_own_image = test(
    "stroppy/tpch-own-image", "1.0.22",
    inputs = [protocol, image.image, image.port, image.user, image.password, image.base, image.env, image.cmd, image.data, image.ready, image.metrics, tpch_fields.scale_factor, tpch_fields.mode, stroppy_fields.query_timeout],
    rules = tpch_rules,
    stand = stand, run = run, steps = [bench],
    measures = [qphh, queries_per_hour, power_seconds, throughput_seconds, pass_seconds], score = [qphh, power_seconds, throughput_seconds, pass_seconds],
    system = lambda i: {NAMES[i.protocol]: i.image[-64:]},
    ranks = [rank("best", qphh, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, protocol], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpch_fields.scale_factor, tpch_fields.mode, protocol], partition = [hw_class()])],
    metrics = query_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
