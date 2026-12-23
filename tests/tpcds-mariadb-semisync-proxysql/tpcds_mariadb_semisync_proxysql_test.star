load("@testing", "t")
load("test.star", "tpcds_mariadb_semisync_proxysql")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.1, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243}}]})

def test_the_stand():
    st = t.stand(tpcds_mariadb_semisync_proxysql, inputs = {})
    t.eq([st.mariadb.count, st.mariadb_replica.count, st.proxysql.count], [1, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_mariadb_semisync_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--benchmark=true" in call["args"], ":6033)" in str(call)], [True, True])
