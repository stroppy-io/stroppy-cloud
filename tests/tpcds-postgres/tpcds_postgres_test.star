load("@testing", "t")
load("test.star", "tpcds_postgres")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_postgres, inputs = {})
    t.eq([st.postgres.count], [1])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_postgres, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--benchmark=true" in call["args"], ":5432/" in str(call)], [True, True])

def test_the_queries_once():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"metrics": {}, "workload_reports": []})}, inputs = {"whole": False})
    t.run(tpcds_postgres, ctx)
    t.eq("--mode" in t.calls(ctx, "container")[-1]["args"], True)

def test_a_phase_is_its_own_time():
    # t_pt is the power phase taken once for each of the four streams.
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_postgres, ctx)
    got = {str(measure): value for measure, value in t.calls(ctx, "record")[-1]["values"].items()}
    t.eq([got['<measure "%s">' % key] for key in ["power_seconds", "throughput_seconds", "maintenance_seconds"]], [360.0, 720.0, 36.0])
