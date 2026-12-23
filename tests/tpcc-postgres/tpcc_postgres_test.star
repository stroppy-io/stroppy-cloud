load("@testing", "t")
load("test.star", "tpcc_postgres")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_one_server_and_the_load():
    st = t.stand(tpcc_postgres, inputs = {})
    t.eq([st.postgres.count, st.postgres_exporter.count, len(st.runner.all())], [1, 1, 1])

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_postgres, ctx)
    first, second = t.calls(ctx, "container")
    t.eq(["--no-steps" in first["args"], "--duration" in second["args"]], [True, True])
