load("@testing", "t")
load("test.star", "tpcds_mysql")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_mysql, inputs = {})
    t.eq([st.mysql.count], [1])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_mysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--benchmark=true" in call["args"], ":3306)" in str(call)], [True, True])

def test_every_counter_of_the_server_is_on():
    st = t.stand(tpcds_mysql, inputs = {})
    conf = "\n".join(list(st.mysql.files(st.db.first()).values()))
    t.eq(["innodb_monitor_enable = all" in conf, "--collect.perf_schema.eventsstatements" in st.mysql_exporter.cmd], [True, True])
