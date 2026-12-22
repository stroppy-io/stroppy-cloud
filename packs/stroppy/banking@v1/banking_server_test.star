load("@testing", "t")
load("banking_server.star", "banking_server")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_every_database_takes_the_load():
    for database in ["postgres-17", "mysql", "picodata"]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = dict({}, database = database))
        t.run(banking_server, ctx)
        t.eq("--accounts" in t.calls(ctx, "container")[-1]["args"], True)
