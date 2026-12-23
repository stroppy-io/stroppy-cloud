load("@testing", "t")
load("test.star", "simple_picodata")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(simple_picodata, inputs = {})
    t.eq([st.picodata.count, st.haproxy.count], [1, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(simple_picodata, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["simple" in str(call), ":4300" in str(call)], [True, True])
