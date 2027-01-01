# TPC-DS on OrioleDB with Patroni behind PgBouncer. Three servers under Patroni. Two entry machines hold HAProxy, which finds the primary, and PgBouncer, which lends its few connections to many clients.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/etcd@v1", "etcd", etcd_metrics = "metrics")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/orioledb@v1", "DISK_FACTOR", orioledb_engine = "engine", orioledb_fields = "cluster_fields", orioledb_metrics = "engine_metrics")
load("stroppy/patroni@v1", "client", "patroni", "url", PATRONI = "VERSION", patroni_metrics = "metrics")
load("stroppy/pgbouncer@v1", "pgbouncer", "pool_for", PGBOUNCER = "VERSION", POOL = "PORT", pgbouncer_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "benchmark", "maintenance_seconds", "one_pass", "pass_seconds", "power_seconds", "qphds", "throughput_seconds", "values",
     tpcds_fields = "fields")

WRITES = 5000

# How many standbys a commit waits for.
sync = input.int("sync", min = 0, max = 2, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = i.scale_factor * 2 * DISK_FACTOR + 10, cls = "ssd", mount = "/data")])
    quorum = role("quorum", count = 3, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    # Every stream and every loader keeps a connection: the queries do not queue in the pooler.
    lent    = i.streams + 20
    dcs     = etcd(on = quorum, data = "data")
    server  = orioledb_engine(i.version, clients = lent + 20, data = "data", queries = i.streams if i.whole else 1)
    cluster = patroni(on = db, etcd = dcs, key = "orioledb", engine = server, sync = i.sync, data = "data")
    writes  = haproxy(on = entry, target = cluster, port = WRITES, check = cluster.primary)
    pool    = pgbouncer(on = entry, target = writes, clients = lent, pool = lent)
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near    = haproxy(on = runner, target = pool, port = POOL, key = "balancer")

    return assemble([db, quorum, entry, runner], [dcs, cluster, writes, pool, near], generator = runner, talks = [to(near, label = "queries", local = True)],
                    extra = database_host(db, huge_pages = cluster.huge_pages))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", POOL)

    if i.whole:
        result = benchmark(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, bench)
    else:
        result = one_pass(ctx, runner, address, client, i.scale_factor, i.query_timeout, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcds_orioledb_patroni_pgbouncer = test(
    "stroppy/tpcds-orioledb-patroni-pgbouncer", "1.0.20",
    inputs = [orioledb_fields.version, sync, tpcds_fields.scale_factor, tpcds_fields.streams, tpcds_fields.whole, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [bench],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds], score = [qphds, power_seconds, pass_seconds],
    system = lambda i: {"OrioleDB": i.version, "Patroni": PATRONI, "HAProxy": HAPROXY, "PgBouncer": PGBOUNCER},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor], partition = [hw_class()])],
    metrics = query_metrics + patroni_metrics + orioledb_metrics + etcd_metrics + haproxy_metrics + pgbouncer_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()), stat(pass_seconds.value())), chart(queries_per_hour.series()))),
)
