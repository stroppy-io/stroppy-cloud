load("@testing", "t")
load("test.star", "banking_mariadb_semisync_proxysql")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(banking_mariadb_semisync_proxysql, inputs = {})
    t.eq([st.mariadb.count, st.mariadb_replica.count, st.proxysql.count], [1, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(banking_mariadb_semisync_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--accounts" in call["args"], ":6033)" in str(call)], [True, True])
