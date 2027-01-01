load("@testing", "t")
load("test.star", "tpch_mariadb_galera_proxysql")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_mariadb_galera_proxysql, inputs = {})
    t.eq([st.mariadb.count, st.mariadb_replica.count, st.proxysql.count, st.balancer.count], [1, 2, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_mariadb_galera_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", "127.0.0.1:6033)" in str(call)], [True, True])
