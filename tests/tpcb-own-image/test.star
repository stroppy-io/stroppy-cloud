# TPC-B on a database from your image. One container of the image you give.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/own-image@v1", "own_image", "own_url", image_fields = "fields")
load("stroppy/protocols@v1", "CLIENTS", "NAMES")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

image = image_fields()
# What the database speaks: stroppy has a driver for each.
protocol = input.choice("protocol", ["postgres", "mysql", "cockroach", "picodata", "ydb"], default = "postgres", facet = "system")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.branches) * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = own_image(on = db, protocol = i.protocol, i = i, data = "data")

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), own_url(i.protocol, i, st.db.first().ip)
    client = CLIENTS[i.protocol]

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_own_image = test(
    "stroppy/tpcb-own-image", "1.0.21",
    inputs = [protocol, image.image, image.port, image.user, image.password, image.base, image.env, image.cmd, image.data, image.ready, image.metrics, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    rules = [rule("!root.procedures || !(root.protocol in ['picodata', 'ydb'])", "no_procedures")],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {NAMES[i.protocol]: i.image[-64:]},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures, protocol], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
