load("@testing", "t")
load("test.star", "tpcc_ydb_managed")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 1200}}]})

def test_the_platform_gives_stroppy_the_token():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_ydb_managed, ctx)
    for call in t.calls(ctx, "container"):
        t.eq([call["managed_ydb"], "-f" in call["args"]], ["database", False])
