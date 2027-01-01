# TPC-C on one OrioleDB behind PgBouncer on a machine of its own.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/orioledb@v1", "DISK_FACTOR", "client", "orioledb", "url", orioledb_fields = "fields", orioledb_metrics = "metrics")
load("stroppy/pgbouncer@v1", "pgbouncer", "pool_for", PGBOUNCER = "VERSION", POOL = "PORT", pgbouncer_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.warehouses) * DISK_FACTOR + 20, cls = "ssd", mount = "/data")])
    pooler = role("pooler")
    runner = role("runner", generator = True)

    # The load goes past the pooler: sixteen connections more.
    lent   = pool_for(env.machine("db").vcpu)
    server = orioledb(on = db, version = i.version, data = "data", clients = lent + 40)
    pool   = pgbouncer(on = pooler, target = server, clients = i.vus, pool = lent)

    return assemble([db, pooler, runner], [server, pool], generator = runner, talks = [to(pool, label = "transactions")],
                    extra = database_host(db, huge_pages = server.huge_pages))

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, direct = st.runner.first(), url(st.db.first().ip)

    # The load is not the question: it goes past the pooler.
    load_data(ctx, runner, direct, client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    result = measure_rate(ctx, runner, url(st.pooler.first().ip, POOL), client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_orioledb_pgbouncer = test(
    "stroppy/tpcc-orioledb-pgbouncer", "1.0.14",
    inputs = [orioledb_fields.version, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc, system = lambda i: {"OrioleDB": i.version, "PgBouncer": PGBOUNCER},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + orioledb_metrics + pgbouncer_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
