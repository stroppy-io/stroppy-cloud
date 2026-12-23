load("@testing", "t")
load("test.star", "tpch_ydb_block")

REPORT = json.encode({"metrics": {}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpch_ydb_block, inputs = {})
    t.eq([st.ydb_storage.count, st.ydb.count], [8, 3])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpch_ydb_block, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--scale-factor" in str(call), ":2136/" in str(call)], [True, True])
