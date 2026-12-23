load("@testing", "t")
load("test.star", "tpch_external")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_external, inputs = {"dsn": "postgresql://app@db.example:5432/app"})
    t.eq([st.runner.count], [1])

def test_the_load_goes_to_the_address_given():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10, "dsn": "postgresql://app@db.example:5432/app"})
    t.run(tpch_external, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", "db.example" in str(call)], [True, True])

def test_the_tables_there_stay():
    for drop_tables, kept in [(False, True), (True, False)]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"dsn": "postgresql://app@db.example:5432/app", "drop_tables": drop_tables})
        t.run(tpch_external, ctx)
        t.eq("drop_schema" in str(t.calls(ctx, "container")[0]["args"]), kept)
