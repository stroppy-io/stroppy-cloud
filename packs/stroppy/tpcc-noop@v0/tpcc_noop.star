# TPC-C against a server that answers and stores nothing. The number is the
# ceiling of stroppy on this machine: a database cannot show more from it.
load("@stand", "role")
load("@test", "file", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/std@v1/pg_noop.star", "client", "pg_noop", "url", PG_NOOP = "VERSION")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcc.star", "errors", "measure_rate", "tpmc", "values", tpcc_fields = "fields")

def stand(i, env):
    noop   = role("noop")
    runner = role("runner", generator = True)
    server = pg_noop(on = noop)

    return assemble([noop, runner], [server], generator = runner, talks = [to(server, label = "transactions")])

work = step("work", progress = progress_of("work"))
report = file("report")

def run(ctx, i, st):
    # Nothing to load: the server keeps no rows.
    runner = st.runner.first()
    result = measure_rate(ctx, runner, url(st.noop.first().ip), client, i.warehouses, i.vus, i.duration, work)

    ctx.save(report, m = runner, path = result.path)
    ctx.record(values(result))

tpcc_noop = test(
    "tpcc_noop",
    inputs = [tpcc_fields.warehouses, tpcc_fields.vus, tpcc_fields.duration],
    stand = stand, run = run, steps = [work],
    measures = [tpmc, errors], score = tpmc, system = {"pg-noop": PG_NOOP},
    files = [report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(tpmc.value()), stat(errors.value())), chart(tpmc.series()))),
)
