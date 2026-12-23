# TPC-C on a Patroni cluster behind PgBouncer: the load asks the pooler, the
# pooler asks HAProxy, HAProxy knows the primary.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "minutes", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/etcd@v1", "etcd")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION")
load("stroppy/patroni@v1", "patroni", PATRONI = "VERSION", patroni_metrics = "metrics", postgres_client = "client", postgres_fields = "fields",
     postgres_url = "url")
load("stroppy/pgbouncer@v1", "pgbouncer", PGBOUNCER = "VERSION", POOL = "PORT")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

WRITES = 5000

# The question of this test: what does a synchronous standby cost?
sync = input.int("sync", min = 0, max = 2, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.warehouses) * 3 + 10, cls = "ssd", mount = "/data")])
    quorum = role("quorum", count = 3, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    front  = role("front")
    pooler = role("pooler")
    runner = role("runner", generator = True)

    dcs     = etcd(on = quorum, data = "data")
    cluster = patroni(on = db, etcd = dcs, version = i.version, sync = i.sync, data = "data", clients = i.vus)
    writes  = haproxy(on = front, target = cluster, port = WRITES, check = cluster.primary)
    pool    = pgbouncer(on = pooler, target = writes, clients = i.vus, pool = 4 * (env.machine("db").vcpu or 8))

    return assemble([db, quorum, front, pooler, runner], [dcs, cluster, writes, pool], generator = runner, talks = [to(pool, label = "transactions")],
                    extra = database_host(db, huge_pages = cluster.huge_pages))

fill, settle, work = step("fill", progress = progress_of("fill")), step("settle"), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    direct = postgres_url(st.haproxy.first().ip, WRITES)

    # The load is not the question: it goes past the pooler.
    load_data(ctx, runner, direct, postgres_client, i.warehouses, fill)
    ctx.sleep(minutes(2), step = settle)          # the standbys catch up with the load
    result = measure_rate(ctx, runner, postgres_url(st.pgbouncer.first().ip, POOL), postgres_client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_patroni_pgbouncer = test(
    "stroppy/tpcc-patroni-pgbouncer", "1.0.0",
    inputs = [postgres_fields.version, sync, tpcc_fields.warehouses, stroppy_fields.vus, stroppy_fields.duration],
    stand = stand, run = run, steps = [fill, settle, work],
    measures = [tpmc, tps, qps, latency, errors], score = tpmc, system = lambda i: {"PostgreSQL": i.version, "Patroni": PATRONI, "PgBouncer": PGBOUNCER, "HAProxy": HAPROXY},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses], partition = [hw_class()])],
    metrics = transaction_metrics + patroni_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(latency.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
