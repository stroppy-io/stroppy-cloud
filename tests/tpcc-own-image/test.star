# TPC-C on a database from your image. One container of the image you give.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "rule", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/own-image@v1", "own_image", "own_url", image_fields = "fields")
load("stroppy/protocols@v1", "CLIENTS", "NAMES")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

image = image_fields()
# What the database speaks: stroppy has a driver for each.
protocol = input.choice("protocol", ["postgres", "mysql", "cockroach", "picodata", "ydb"], default = "postgres", facet = "system")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.warehouses) * 2 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    server = own_image(on = db, protocol = i.protocol, i = i, data = "data")

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), own_url(i.protocol, i, st.db.first().ip)
    client = CLIENTS[i.protocol]

    load_data(ctx, runner, address, client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    result = measure_rate(ctx, runner, address, client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_own_image = test(
    "stroppy/tpcc-own-image", "1.0.18",
    inputs = [protocol, image.image, image.port, image.user, image.password, image.base, image.env, image.cmd, image.data, image.ready, image.metrics, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    rules = [rule("!root.procedures || !(root.protocol in ['picodata', 'ydb'])", "no_procedures"),
             rule("root.terminals != 'strict' || root.protocol != 'picodata'", "no_strict_terminals")],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc,
    system = lambda i: {NAMES[i.protocol]: i.image[-64:]},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures, protocol], partition = [hw_class()])],
    metrics = transaction_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
