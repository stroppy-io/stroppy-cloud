# TPC-C on OrioleDB under Patroni. The whole test is here: the machines, what runs
# on them, who talks to whom, the order of work, the result.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/etcd@v1", "etcd", etcd_metrics = "metrics")
load("stroppy/execute-sql@v1", "execute_once", "statement_failed")
load("stroppy/haproxy@v1", "haproxy", HAPROXY = "VERSION", haproxy_metrics = "metrics")
load("stroppy/orioledb@v1", "DISK_FACTOR", orioledb_engine = "engine", orioledb_fields = "cluster_fields", orioledb_metrics = "engine_metrics")
load("stroppy/patroni@v1", "caught_up", "patroni", PATRONI = "VERSION", patroni_metrics = "metrics", postgres_client = "client",
     postgres_url = "url")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "errors", "progress_of", "qps", "tps", stroppy_failures = "failures",
     stroppy_fields = "fields")
load("stroppy/tpcc@v1", "ceiling", "gigabytes", "latency", "load_data", "measure_rate", "response", "tpmc", "transaction_metrics", "values",
     tpcc_fields = "fields")

WRITES = 5000

# The question of this test: what does a synchronous standby cost?
sync = input.int("sync", min = 0, max = 2, default = 1, facet = "option")

def stand(i, env):
    # Every commit waits for the journal: on the disk of the tables it would
    # wait for their reads and checkpoints too.
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.warehouses) * DISK_FACTOR + 10, cls = "ssd", mount = "/data"),
                                            disk("wal", need = gigabytes(i.warehouses) * 0.3 + 20, cls = "ssd", mount = "/wal")])
    quorum = role("quorum", count = 3, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    dcs     = etcd(on = quorum, data = "data")
    server  = orioledb_engine(i.version, clients = i.vus, data = "data", wal = "wal")
    cluster = patroni(on = db, etcd = dcs, key = "orioledb", engine = server, sync = i.sync, data = "data", wal = "wal")
    writes  = haproxy(on = front, target = cluster, port = WRITES, check = cluster.primary)

    return assemble([db, quorum, front, runner], [dcs, cluster, writes], generator = runner, talks = [to(writes, label = "transactions")],
                    extra = database_host(db, huge_pages = cluster.huge_pages, journal = "/wal"))

fill, settle, work = step("fill", progress = progress_of("fill")), step("settle"), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    url = postgres_url(st.haproxy.first().ip, WRITES)

    load_data(ctx, runner, url, postgres_client, i.warehouses, fill, procedures = i.procedures, terminals = i.terminals)
    execute_once(ctx, runner, url, postgres_client, caught_up(st.db), settle, name = "standbys")
    result = measure_rate(ctx, runner, url, postgres_client, i.warehouses, i.vus, i.duration, work, procedures = i.procedures, terminals = i.terminals,
                          warmup = i.warmup)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_orioledb_patroni = test(
    "stroppy/tpcc-orioledb-patroni", "1.0.19",
    inputs = [orioledb_fields.version, sync, tpcc_fields.warehouses, tpcc_fields.terminals, stroppy_fields.vus, stroppy_fields.duration, tpcc_fields.warmup, tpcc_fields.procedures],
    stand = stand, run = run, steps = [fill, settle, work],
    measures = [tpmc, tps, qps, response, latency, errors, ceiling], score = tpmc, system = lambda i: {"OrioleDB": i.version, "Patroni": PATRONI, "HAProxy": HAPROXY},
    ranks = [rank("best", tpmc, aggregate = "best", compare_by = [tpcc_fields.warehouses, tpcc_fields.terminals, tpcc_fields.procedures], partition = [hw_class()])],
    metrics = transaction_metrics + patroni_metrics + orioledb_metrics + etcd_metrics + haproxy_metrics,
    files = [report], failures = stroppy_failures + [statement_failed],
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(response.value()), stat(errors.value())), chart(tpmc.series()), chart(latency.series()))),
)
