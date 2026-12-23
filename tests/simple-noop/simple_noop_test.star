load("@testing", "t")
load("test.star", "simple_noop")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(simple_noop, inputs = {})
    t.eq([st.runner.count], [1])

def test_the_load_goes_to_nobody():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(simple_noop, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["simple" in str(call), "noop://localhost" in str(call)], [True, True])
