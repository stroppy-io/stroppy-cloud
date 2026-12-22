load("@testing", "t")
load("tpcc_noop.star", "tpcc_noop")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_measures_without_a_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_noop, ctx)
    calls = t.calls(ctx, "container")
    t.eq(len(calls), 1)
    t.eq("--duration" in calls[0]["args"], True)
