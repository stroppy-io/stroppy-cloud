# TPC-C on one PostgreSQL behind PgBouncer, on a machine of its own, and the
# same without it: the pooler is the only difference.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/pgbouncer@v1", "pgbouncer", PGBOUNCER = "VERSION", POOL = "PORT")
load("stroppy/postgres@v1", "client", "postgres", "url", postgres_fields = "fields", postgres_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

pooled = input.bool("pooled", default = True) # the system names it

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.warehouses) * 2 + 20, cls = "ssd", mount = "/data")])
    front  = role("front", count = 1 if i.pooled else 0)
    runner = role("runner", generator = True)

    server = postgres(on = db, version = i.version, data = "data", clients = i.vus)
    parts  = [server, pgbouncer(on = front, target = server, clients = i.vus)] if i.pooled else [server]

    return assemble([db, front, runner], parts, generator = runner, talks = [to(parts[-1], label = "transactions")],
                    extra = database_host(db, huge_pages = server.huge_pages))

def system(i):
    return {"PostgreSQL": i.version, "PgBouncer": PGBOUNCER} if i.pooled else {"PostgreSQL": i.version}

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, direct = st.runner.first(), url(st.db.first().ip)

    # The load is not the question: it goes past the pooler.
    load_data(ctx, runner, direct, client, i.warehouses, fill)
    result = measure_rate(ctx, runner, url(st.front.first().ip, POOL) if i.pooled else direct, client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_pgbouncer = test(
    "stroppy/tpcc-pgbouncer", "1.0.0",
    inputs = [postgres_fields.version, pooled, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc, system = system,
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, pooled], partition = [hw_class()])],
    metrics = transaction_metrics + postgres_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
