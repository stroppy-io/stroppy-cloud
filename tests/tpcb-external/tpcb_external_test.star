load("@testing", "t")
load("test.star", "tpcb_external")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_external, inputs = {"dsn": "postgresql://app@db.example:5432/app"})
    t.eq([st.runner.count], [1])

def test_the_load_goes_to_the_address_given():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True, "dsn": "postgresql://app@db.example:5432/app"})
    t.run(tpcb_external, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), "db.example" in str(call)], [True, True])

def test_the_tables_there_stay():
    for drop_tables, kept in [(False, True), (True, False)]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"dsn": "postgresql://app@db.example:5432/app", "drop_tables": drop_tables})
        t.run(tpcb_external, ctx)
        t.eq("drop_schema" in str(t.calls(ctx, "container")[0]["args"]), kept)
