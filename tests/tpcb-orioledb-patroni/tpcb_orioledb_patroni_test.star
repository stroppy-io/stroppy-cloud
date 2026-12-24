load("@testing", "t")
load("test.star", "tpcb_orioledb_patroni")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_orioledb_patroni, inputs = {})
    t.eq([st.orioledb.count, st.etcd.count, st.haproxy.count], [3, 3, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_orioledb_patroni, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), ":5000/" in str(call)], [True, True])
