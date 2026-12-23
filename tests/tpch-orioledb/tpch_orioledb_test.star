load("@testing", "t")
load("test.star", "tpch_orioledb")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_orioledb, inputs = {})
    t.eq([st.orioledb.count], [1])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_orioledb, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", ":5432/" in str(call)], [True, True])

def test_every_beta_has_its_image():
    for version in ["beta17-pg16", "beta18-pg18", "beta19-pg17"]:
        st = t.stand(tpch_orioledb, inputs = {"version": version})
        t.eq(st.orioledb.image, "orioledb/orioledb:" + version)
