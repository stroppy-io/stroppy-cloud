# TPC-B on OrioleDB with Patroni behind PgBouncer. Three servers under Patroni with their journals on disks of their own. Two entry machines hold HAProxy, which finds the primary, and PgBouncer, which lends its few connections to many clients.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/etcd@v1", "etcd", etcd_metrics = "metrics")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/orioledb@v1", "DISK_FACTOR", orioledb_engine = "engine", orioledb_fields = "cluster_fields", orioledb_metrics = "engine_metrics")
load("stroppy/patroni@v1", "client", "patroni", "url", PATRONI = "VERSION", patroni_metrics = "metrics")
load("stroppy/pgbouncer@v1", "pgbouncer", "pool_for", "processes_for", PGBOUNCER = "VERSION", POOL = "PORT", pgbouncer_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "latency", "progress_of", "qps", "tps", "transaction_metrics", "values", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcb@v1", "gigabytes", "tpcb", tpcb_fields = "fields")

WRITES = 5000

# How many standbys a commit waits for.
sync = input.int("sync", min = 0, max = 2, default = 1, facet = "option")

def stand(i, env):
    # Every commit waits for the journal: on the disk of the tables it would
    # wait for their reads and checkpoints too.
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.branches) * DISK_FACTOR + 10, cls = "ssd", mount = "/data"),
                                            disk("wal", need = gigabytes(i.branches) * 0.3 + 20, cls = "ssd", mount = "/wal")])
    quorum = role("quorum", count = 3, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    entry  = role("entry", count = 2)
    runner = role("runner", generator = True)

    lent    = pool_for(env.machine("db").vcpu)
    dcs     = etcd(on = quorum, data = "data")
    server  = orioledb_engine(i.version, clients = lent + 20, data = "data", wal = "wal")
    cluster = patroni(on = db, etcd = dcs, key = "orioledb", engine = server, sync = i.sync, data = "data", wal = "wal")
    writes  = haproxy(on = entry, target = cluster, port = WRITES, check = cluster.primary)
    pool    = pgbouncer(on = entry, target = writes, clients = i.vus, pool = lent, processes = processes_for(env.machine("entry").vcpu))
    # What a load balancer of the network is to an application: one address
    # over both entry machines.
    near    = haproxy(on = runner, target = pool, port = POOL, key = "balancer")

    return assemble([db, quorum, entry, runner], [dcs, cluster, writes, pool, near], generator = runner, talks = [to(near, label = "transactions", local = True)],
                    extra = database_host(db, huge_pages = cluster.huge_pages, journal = "/wal"))

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url("127.0.0.1", POOL)

    result = tpcb(ctx, runner, address, client, i.branches, i.vus, i.duration, work, procedures = i.procedures)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcb_orioledb_patroni_pgbouncer = test(
    "stroppy/tpcb-orioledb-patroni-pgbouncer", "1.0.18",
    inputs = [orioledb_fields.version, sync, tpcb_fields.branches, stroppy_fields.vus, stroppy_fields.duration, tpcb_fields.procedures],
    stand = stand, run = run, steps = [work],
    measures = [tps, qps, latency, errors], score = tps,
    system = lambda i: {"OrioleDB": i.version, "Patroni": PATRONI, "HAProxy": HAPROXY, "PgBouncer": PGBOUNCER},
    ranks = [rank("best", tps, aggregate = "best", compare_by = [tpcb_fields.branches, tpcb_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + patroni_metrics + orioledb_metrics + etcd_metrics + haproxy_metrics + pgbouncer_metrics,
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tps.value()), stat(qps.value()), stat(latency.value()), stat(errors.value())), chart(tps.series()), chart(latency.series()))),
)
