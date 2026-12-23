load("@testing", "t")
load("test.star", "tpcc_mysql")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_mysql, inputs = {})
    t.eq([st.mysql.count], [1])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_mysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), ":3306)" in str(call)], [True, True])

def test_every_counter_of_the_server_is_on():
    st = t.stand(tpcc_mysql, inputs = {})
    conf = "\n".join(list(st.mysql.files(st.db.first()).values()))
    t.eq(["innodb_monitor_enable = all" in conf, "--collect.perf_schema.eventsstatements" in st.mysql_exporter.cmd], [True, True])
