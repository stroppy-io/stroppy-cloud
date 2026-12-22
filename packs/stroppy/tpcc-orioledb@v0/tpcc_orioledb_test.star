load("@testing", "t")
load("tpcc_orioledb.star", "tpcc_orioledb")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_one_server_with_its_exporter():
    st = t.stand(tpcc_orioledb, inputs = {})
    t.eq([len(st.db.all()), st.orioledb.count, st.orioledb_exporter.count], [1, 1, 1])

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_orioledb, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)
