# pgbench on PostgreSQL. The server is taken from std; the load, the
# measures and the way to read them are the test's own.
load("@stand", "disk", "role")
load("@test", "failure", "file", "input", "measure", "seconds", "step", "test")
load("@ui", "grid", "pages", "section", "stat")
load("stroppy/postgres@v1", "postgres", postgres_fields = "fields", postgres_metrics = "metrics", postgres_url = "url")
load("stroppy/std@v1", "assemble", "database_host", "to")

scale   = input.int("scale", min = 1, max = 100000, default = 100, facet = "scale")
clients = input.int("clients", min = 1, max = 10000, default = 32, facet = "workload")
length  = input.duration("length", default = seconds(300), facet = "workload")

tps     = measure("tps", unit = "tps", better = "higher")
latency = measure("latency", unit = "ms", better = "lower")
output  = file("output", kind = "text")
pgbench_failed = failure("pgbench_failed")

# What stands on the machines.
def stand(i, env):
    db     = role("db", disks = [disk("data", need = i.scale * 0.016 * 3 + 5, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    server = postgres(on = db.first(), version = i.version, data = "data", clients = i.clients)
    return assemble([db, runner], [server], generator = runner, talks = [to(server, label = "transactions")],
                    extra = database_host(db, huge_pages = server.huge_pages))

# What happens once it is up, and what is kept of it.
fill, work = step("fill"), step("work")

def run(ctx, i, st):
    url = postgres_url(st.postgres.first().ip)

    def bench(args, step):
        result = ctx.container(st.runner.first(), "postgres:" + i.version, args = ["pgbench"] + args + [url], step = step)
        if not result.ok:
            ctx.fail(pgbench_failed, cause = result)
        return result.stdout

    bench(["-i", "-s", str(i.scale)], fill)
    said = bench(["-c", str(i.clients), "-j", "8", "-T", str(int(i.length.seconds))], work)

    ctx.save(output, said)
    ctx.record({tps: number(said, "tps = "), latency: number(said, "latency average = ")})

def number(text, before):
    """The number pgbench prints after a phrase; 0 when it did not."""
    _, found, rest = text.partition(before)
    return float(rest.split(" ")[0]) if found else 0.0

pgbench = test(
    "stroppy/pgbench", "1.0.0",
    inputs = [postgres_fields.version, scale, clients, length], stand = stand, run = run, steps = [fill, work],
    measures = [tps, latency], score = tps, system = lambda i: {"PostgreSQL": i.version},
    metrics = postgres_metrics, files = [output], failures = [pgbench_failed],
    pages = pages(results = section("results", grid(stat(tps.value()), stat(latency.value())))),
)
