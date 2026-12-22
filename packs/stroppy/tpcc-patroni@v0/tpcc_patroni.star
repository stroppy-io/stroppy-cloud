# TPC-C on a Patroni cluster. The whole test is here: the machines, what runs
# on them, who talks to whom, the order of work, the result.
load("@stand", "disk", "role")
load("@test", "file", "input", "minutes", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/etcd.star", "etcd")
load("stroppy/std@v1/haproxy.star", "haproxy", HAPROXY = "VERSION")
load("stroppy/std@v1/machine.star", "database_host")
load("stroppy/std@v1/postgres.star", "PATRONI", "patroni", postgres_client = "client", postgres_fields = "fields", postgres_url = "url")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcc.star", "errors", "gigabytes", "load_data", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

WRITES = 5000

# The question of this test: what does a synchronous standby cost?
sync = input.int("sync", min = 0, max = 2, default = 1, facet = "option")

def stand(i, env):
    db     = role("db", count = 3, disks = [disk("data", need = gigabytes(i.warehouses) * 3 + 10, cls = "ssd", mount = "/data")])
    quorum = role("quorum", count = 3, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    front  = role("front")
    runner = role("runner", generator = True)

    dcs     = etcd(on = quorum, data = "data")
    cluster = patroni(on = db, etcd = dcs, version = i.version, sync = i.sync, data = "data", clients = i.vus)
    writes  = haproxy(on = front, target = cluster, port = WRITES, check = cluster.primary)

    return assemble([db, quorum, front, runner], [dcs, cluster, writes], generator = runner, talks = [to(writes, label = "transactions")],
                    extra = database_host(db, huge_pages = cluster.huge_pages))

fill, settle, work = step("fill", progress = progress_of("fill")), step("settle"), step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    url = postgres_url(st.haproxy.first().ip, WRITES)

    load_data(ctx, runner, url, postgres_client, i.warehouses, fill)
    ctx.sleep(minutes(2), step = settle)          # the standbys catch up with the load
    result = measure_rate(ctx, runner, url, postgres_client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_patroni = test(
    "tpcc_patroni",
    inputs = [postgres_fields.version, sync, tpcc_fields.warehouses, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [fill, settle, work],
    measures = [tpmc, errors], score = tpmc, system = lambda i: {"PostgreSQL": i.version, "Patroni": PATRONI, "HAProxy": HAPROXY},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(errors.value())), chart(tpmc.series()))),
)
