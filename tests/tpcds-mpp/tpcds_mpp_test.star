load("@testing", "t")
load("test.star", "tpcds_mpp")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.1, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243}}]})

def test_the_stand_follows_the_hosts():
    st = t.stand(tpcds_mpp, inputs = {"hosts": 3})
    t.eq([len(st.segments.all()), st.mpp.count, st.mpp_segments.count], [3, 1, 3])

def test_the_whole_sequence_in_the_dialect_of_the_family():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"streams": 6})
    t.run(tpcds_mpp, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq("--benchmark=true" in args, True)
    t.eq([args[args.index("--streams") + 1], args[args.index("--sql-dialect") + 1]], ["6", "gp"])
