load("@testing", "t")
load("test.star", "tpch_mysql_semisync_proxysql")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_mysql_semisync_proxysql, inputs = {})
    t.eq([st.mysql.count, st.mysql_replica.count, st.proxysql.count], [1, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_mysql_semisync_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", ":6033)" in str(call)], [True, True])

def test_a_commit_waits_for_the_replicas_asked():
    st = t.stand(tpch_mysql_semisync_proxysql, inputs = {"acks": 2})
    t.eq("wait_for_replica_count = 2\n" in "\n".join(list(st.mysql.files(st.db.first()).values())), True)
