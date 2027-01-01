# TPC-B on PostgreSQL behind PgBouncer. One server behind a pooler: many clients, few server connections.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/pgbouncer@v1", "pgbouncer", "pool_for", PGBOUNCER = "VERSION", POOL = "PORT", pgbouncer_metrics = "metrics")
load("stroppy/postgres@v1", "client", "postgres", "url", postgres_fields = "fields", postgres_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = gigabytes(i.branches) * 2 + 20, cls = "ssd", mount = "/data")])
    pooler = role("pooler")
    runner = role("runner", generator = True)

    lent    = pool_for(env.machine("db").vcpu)
    server  = postgres(on = db, version = i.version, data = "data", clients = lent + 20)
    pool    = pgbouncer(on = pooler, target = server, clients = i.vus, pool = lent)

    return assemble([db, pooler, runner], [server, pool], generator = runner, talks = [to(pool, label = "transactions")],
                    extra = database_host(db, huge_pages = server.huge_pages))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.pgbouncer.first().ip, POOL)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_pgbouncer = test(
    "stroppy/tpcb-pgbouncer", "1.0.13",
    inputs = [postgres_fields.version, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"PostgreSQL": i.version, "PgBouncer": PGBOUNCER},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + postgres_metrics + pgbouncer_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
