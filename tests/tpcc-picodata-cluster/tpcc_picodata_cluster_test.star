load("@testing", "t")
load("test.star", "tpcc_picodata_cluster")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_picodata_cluster, inputs = {})
    t.eq([st.picodata.count, st.haproxy.count], [3, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_picodata_cluster, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/tx" in str(call), ":4327" in str(call)], [True, True])

def test_paced_users_share_the_connections():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"warehouses": 2000, "vus": 1024, "terminals": "paced"})
    t.run(tpcc_picodata_cluster, ctx)
    work = " ".join(t.calls(ctx, "container")[-1]["args"])
    t.eq(["--pacing=true" in work, "--vus 20000" in work, "postgres.maxConns=1024" in work], [True, True, True])
