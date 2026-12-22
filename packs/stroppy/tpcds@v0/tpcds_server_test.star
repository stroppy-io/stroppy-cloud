load("@testing", "t")
load("tpcds_server.star", "tpcds_server")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.1, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243}}]})

def test_the_sequence_or_one_pass():
    for whole in [True, False]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"whole": whole})
        t.run(tpcds_server, ctx)
        t.eq("--benchmark=true" in t.calls(ctx, "container")[0]["args"], whole)
