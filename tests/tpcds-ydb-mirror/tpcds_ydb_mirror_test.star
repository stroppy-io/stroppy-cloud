load("@testing", "t")
load("test.star", "tpcds_ydb_mirror")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "sequence_valid": True, "qphds_at_sf": 1200, "phases": [{"name": "power", "status": "completed", "seconds": 40}]}}]})

def test_the_stand():
    st = t.stand(tpcds_ydb_mirror, inputs = {})
    t.eq([st.ydb_storage.count, st.ydb.count], [9, 3])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"whole": False})
    t.run(tpcds_ydb_mirror, ctx)
    call = t.calls(ctx, "container")[0]
    t.eq(["--mode" in call["args"], ":2136/" in str(call)], [True, True])

def test_the_whole_sequence_yields_the_score():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"streams": 6})
    t.run(tpcds_ydb_mirror, ctx)
    args = t.calls(ctx, "container")[-1]["args"]
    t.eq(["--benchmark=true" in args, args[args.index("--streams") + 1]], [True, "6"])
    got = {str(measure): value for measure, value in t.calls(ctx, "record")[-1]["values"].items()}
    t.eq(got, {'<measure "power_seconds">': 40, '<measure "qphds">': 1200})
