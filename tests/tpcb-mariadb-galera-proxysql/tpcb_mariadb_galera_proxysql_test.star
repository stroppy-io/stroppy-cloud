load("@testing", "t")
load("test.star", "tpcb_mariadb_galera_proxysql")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_mariadb_galera_proxysql, inputs = {})
    t.eq([st.mariadb.count, st.mariadb_replica.count, st.proxysql.count, st.balancer.count], [1, 2, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_mariadb_galera_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), "127.0.0.1:6033)" in str(call)], [True, True])
