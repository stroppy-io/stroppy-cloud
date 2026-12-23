load("@testing", "t")
load("test.star", "tpch_picodata_cluster")

REPORT = json.encode({"metrics": {}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpch_picodata_cluster, inputs = {})
    t.eq([st.picodata.count, st.haproxy.count], [3, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpch_picodata_cluster, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--scale-factor" in str(call), ":4327" in str(call)], [True, True])
