load("@testing", "t")
load("test.star", "tpcc_orioledb")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_one_server_and_the_load():
    st = t.stand(tpcc_orioledb, inputs = {})
    t.eq([st.orioledb.count, st.orioledb_exporter.count, len(st.runner.all())], [1, 1, 1])

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_orioledb, ctx)
    first, second = t.calls(ctx, "container")
    t.eq(["--no-steps" in first["args"], "--duration" in second["args"]], [True, True])

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_orioledb, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, True])

def test_every_beta_has_its_image():
    for version in ["beta17-pg16", "beta18-pg18", "beta19-pg17"]:
        st = t.stand(tpcc_orioledb, inputs = {"version": version})
        t.eq(st.orioledb.image, "orioledb/orioledb:" + version)
