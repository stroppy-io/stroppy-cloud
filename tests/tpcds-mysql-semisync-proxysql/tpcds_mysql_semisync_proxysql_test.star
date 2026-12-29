load("@testing", "t")
load("test.star", "tpcds_mysql_semisync_proxysql")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_mysql_semisync_proxysql, inputs = {})
    t.eq([st.mysql.count, st.mysql_replica.count, st.proxysql.count], [1, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_mysql_semisync_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--benchmark=true" in call["args"], ":6033)" in str(call)], [True, True])

def test_a_commit_waits_for_the_replicas_asked():
    st = t.stand(tpcds_mysql_semisync_proxysql, inputs = {"acks": 2})
    t.eq("wait_for_replica_count = 2\n" in "\n".join(list(st.mysql.files(st.db.first()).values())), True)
