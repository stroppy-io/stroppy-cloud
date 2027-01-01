# Banking on a database from your image. One container of the image you give.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/banking@v1", "banking", banking_fields = "fields")
load("stroppy/own-image@v1", "own_image", "own_url", image_fields = "fields")
load("stroppy/protocols@v1", "CLIENTS", "NAMES")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")

image = image_fields()
# What the database speaks: stroppy has a driver for each.
protocol = input.choice("protocol", ["postgres", "mysql", "cockroach", "picodata"], default = "postgres", facet = "system")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.accounts * 0.0000001 * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = own_image(on = db, protocol = i.protocol, i = i, data = "data")

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), own_url(i.protocol, i, st.db.first().ip)
    client = CLIENTS[i.protocol]

    result = banking(ctx, runner, address, client, i.accounts, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

banking_own_image = test(
    "stroppy/banking-own-image", "1.0.18",
    inputs = [protocol, image.image, image.port, image.user, image.password, image.base, image.env, image.cmd, image.data, image.ready, image.metrics, banking_fields.accounts, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {NAMES[i.protocol]: i.image[-64:]},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [banking_fields.accounts, protocol], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
