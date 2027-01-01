load("@testing", "t")
load("test.star", "tpcc_mysql_group")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_mysql_group, inputs = {})
    t.eq([st.mysql.count, st.mysql_replica.count], [1, 2])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_mysql_group, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), ":3306)" in str(call)], [True, True])

def test_the_measurement_waits_for_the_replicas():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_mysql_group, ctx)
    fill, wait, work = [str(call) for call in t.calls(ctx, "container")]
    t.eq(["WAIT_FOR_EXECUTED_GTID_SET('$held'" in one for one in [fill, wait, work]], [False, True, False])
