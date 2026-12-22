# TPC-H on one server, the database chosen at launch. Not on pg-noop:
# a query it does not run takes no time.
load("@stand", "disk", "role")
load("@test", "file", "input", "rule", "step", "test")
load("@ui", "grid", "pages", "section", "stat")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/servers.star", "SERVERS", "disk_gb", "server", "server_host")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpch.star", "pass_seconds", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields", tpch_rules = "rules")

database = input.choice("database", [name for name in SERVERS if name != "pg-noop"], default = "postgres-17", facet = "system")

# Analytic queries: many cores for one query, room for sorts and hashes.
ANALYTIC = {"max_parallel_workers_per_gather": 4, "work_mem": "256MB", "jit": "off"}

def stand(i, env):
    db     = role("db", disks = [disk("data", need = disk_gb(i.database, i.scale_factor * 2), cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    chosen = server(i.database, on = db, data = "data", clients = 40, settings = ANALYTIC if SERVERS[i.database].name in ["PostgreSQL", "OrioleDB"] else {})

    return assemble([db, runner], [chosen], generator = runner, talks = [to(chosen, label = "queries")], extra = server_host(i.database, db, chosen))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner, chosen = st.runner.first(), SERVERS[i.database]
    address = chosen.url(st.db.first().ip)

    result = tpch(ctx, runner, address, chosen.client, i.scale_factor, i.mode, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_server = test(
    "tpch_server",
    inputs = [database, tpch_fields.scale_factor, tpch_fields.mode],
    rules = tpch_rules + [rule("!(root.database in ['picodata', 'ydb']) || root.mode == 'pass'", "only_a_pass")],
    stand = stand, run = run, steps = [bench],
    measures = [qphh, power_seconds, throughput_seconds, pass_seconds], score = qphh, system = lambda i: {SERVERS[i.database].name: SERVERS[i.database].version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(pass_seconds.value())))),
)
