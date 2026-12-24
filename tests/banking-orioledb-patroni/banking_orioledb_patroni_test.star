load("@testing", "t")
load("test.star", "banking_orioledb_patroni")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(banking_orioledb_patroni, inputs = {})
    t.eq([st.orioledb.count, st.etcd.count, st.haproxy.count], [3, 3, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(banking_orioledb_patroni, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--accounts" in call["args"], ":5000/" in str(call)], [True, True])
