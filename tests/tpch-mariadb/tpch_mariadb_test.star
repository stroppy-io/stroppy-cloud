load("@testing", "t")
load("test.star", "tpch_mariadb")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_mariadb, inputs = {})
    t.eq([st.mariadb.count], [1])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_mariadb, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", ":3306)" in str(call)], [True, True])

def test_every_counter_of_the_server_is_on():
    st = t.stand(tpch_mariadb, inputs = {})
    conf = "\n".join(list(st.mariadb.files(st.db.first()).values()))
    t.eq(["innodb_monitor_enable = all" in conf, "--collect.info_schema.tablestats" in st.mariadb_exporter.cmd], [True, True])
