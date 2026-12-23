load("@testing", "t")
load("test.star", "simple_server")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_every_database_takes_the_load():
    for database in ["postgres-17", "mysql", "pg-noop"]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = dict({}, database = database))
        t.run(simple_server, ctx)
        t.eq("--vus" in t.calls(ctx, "container")[-1]["args"], True)

def test_a_database_that_runs_elsewhere_keeps_its_tables():
    for drop_tables, kept in [(False, True), (True, False)]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"database": "external", "dsn": "postgresql://app@db:5432/app", "drop_tables": drop_tables})
        t.run(simple_server, ctx)
        t.eq("drop_schema" in t.calls(ctx, "container")[-1]["args"], kept)

def test_only_a_raised_database_takes_a_machine():
    for inputs, machines in [({}, 1), ({"database": "own-image"}, 1), ({"database": "external", "dsn": "postgresql://app@db:5432/app"}, 0), ({"database": "noop"}, 0)]:
        t.eq(len(t.stand(simple_server, inputs = inputs).db.all()), machines)
