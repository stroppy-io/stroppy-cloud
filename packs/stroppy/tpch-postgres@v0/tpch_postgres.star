# TPC-H on one PostgreSQL server.
load("@stand", "disk", "role")
load("@test", "file", "step", "test")
load("@ui", "grid", "pages", "section", "stat")
load("stroppy/std@v1/machine.star", "database_host")
load("stroppy/std@v1/postgres.star", "client", "postgres", "url", postgres_fields = "fields")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpch.star", "power_seconds", "qphh", "throughput_seconds", "tpch", "values", tpch_fields = "fields")

def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.scale_factor * 4 + 20, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)

    # Analytic queries: many cores for one query, large sorts and hashes.
    server = postgres(on = db, version = i.version, data = "data", clients = 40, settings = {
        "max_parallel_workers_per_gather": 4, "work_mem": "256MB", "jit": "off",
    })

    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "queries")], extra = database_host(db, huge_pages = server.huge_pages))

bench = step("bench", progress = progress_of("bench"))
report = file("report")

def run(ctx, i, st):
    runner = st.runner.first()
    result = tpch(ctx, runner, url(st.db.first().ip), client, i.scale_factor, i.mode, bench)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpch_postgres = test(
    "tpch_postgres",
    inputs = [postgres_fields.version, tpch_fields.scale_factor, tpch_fields.mode],
    stand = stand, run = run, steps = [bench],
    measures = [qphh, power_seconds, throughput_seconds], score = qphh, system = lambda i: {"PostgreSQL": i.version},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(qphh.value()), stat(power_seconds.value()), stat(throughput_seconds.value())))),
)
