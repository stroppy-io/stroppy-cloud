load("@testing", "t")
load("test.star", "tpch_ydb_mirror")

REPORT = json.encode({"metrics": {}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpch_ydb_mirror, inputs = {})
    t.eq([st.ydb_storage.count, st.ydb.count], [9, 3])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpch_ydb_mirror, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--scale-factor" in str(call), ":2136/" in str(call)], [True, True])
