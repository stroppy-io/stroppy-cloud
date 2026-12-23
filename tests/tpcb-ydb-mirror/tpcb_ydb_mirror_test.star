load("@testing", "t")
load("test.star", "tpcb_ydb_mirror")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_ydb_mirror, inputs = {})
    t.eq([st.ydb_storage.count, st.ydb.count], [9, 3])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcb_ydb_mirror, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/tx" in str(call), ":2136/" in str(call)], [True, True])
