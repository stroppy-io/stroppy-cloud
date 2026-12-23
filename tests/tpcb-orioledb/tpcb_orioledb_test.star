load("@testing", "t")
load("test.star", "tpcb_orioledb")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_orioledb, inputs = {})
    t.eq([st.orioledb.count], [1])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_orioledb, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), ":5432/" in str(call)], [True, True])

def test_every_beta_has_its_image():
    for version in ["beta17-pg16", "beta18-pg18", "beta19-pg17"]:
        st = t.stand(tpcb_orioledb, inputs = {"version": version})
        t.eq(st.orioledb.image, "orioledb/orioledb:" + version)
