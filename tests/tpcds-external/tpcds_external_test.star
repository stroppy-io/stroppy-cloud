load("@testing", "t")
load("test.star", "tpcds_external")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_external, inputs = {"dsn": "postgresql://app@db.example:5432/app"})
    t.eq([st.runner.count], [1])

def test_the_load_goes_to_the_address_given():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"dsn": "postgresql://app@db.example:5432/app"})
    t.run(tpcds_external, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--benchmark=true" in call["args"], "db.example" in str(call)], [True, True])

def test_the_tables_there_stay():
    for drop_tables, kept in [(False, True), (True, False)]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"dsn": "postgresql://app@db.example:5432/app", "drop_tables": drop_tables})
        t.run(tpcds_external, ctx)
        t.eq("drop_schema" in str(t.calls(ctx, "container")[0]["args"]), kept)
