load("@testing", "t")
load("test.star", "tpcc_ydb_dedicated")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_ydb_dedicated, inputs = {})
    t.eq([st.runner.count], [1])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_ydb_dedicated, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/tx" in str(call), "ydb" in str(call)], [True, True])
