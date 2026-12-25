load("@testing", "t")
load("test.star", "tpcds_ydb_mirror")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.query_benchmark", "status": "ok", "data": {"phases": [
    {"name": "power", "complete": True, "seconds": 40}, {"name": "throughput", "complete": False, "seconds": 9}]}}]})

def test_the_stand():
    st = t.stand(tpcds_ydb_mirror, inputs = {})
    t.eq([st.ydb_storage.count, st.ydb.count], [9, 3])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_ydb_mirror, ctx)
    call = t.calls(ctx, "container")[0]
    t.eq(["--mode" in call["args"], ":2136/" in str(call)], [True, True])

def test_the_streams_follow_the_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"streams": 6})
    t.run(tpcds_ydb_mirror, ctx)
    args = t.calls(ctx, "container")[-1]["args"]
    t.eq(["--query-benchmark=true" in args, args[args.index("--streams") + 1]], [True, "6"])
