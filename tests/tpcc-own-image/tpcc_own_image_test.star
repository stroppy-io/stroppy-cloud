load("@testing", "t")
load("test.star", "tpcc_own_image")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_own_image, inputs = {})
    t.eq([st.own_image.count], [1])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_own_image, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), ":5432/" in str(call)], [True, True])
