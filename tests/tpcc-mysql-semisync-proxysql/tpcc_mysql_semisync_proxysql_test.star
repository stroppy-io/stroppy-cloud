load("@testing", "t")
load("test.star", "tpcc_mysql_semisync_proxysql")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_mysql_semisync_proxysql, inputs = {})
    t.eq([st.mysql.count, st.mysql_replica.count, st.proxysql.count], [1, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_mysql_semisync_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), ":6033)" in str(call)], [True, True])

def test_a_commit_waits_for_the_replicas_asked():
    st = t.stand(tpcc_mysql_semisync_proxysql, inputs = {"acks": 2})
    t.eq("wait_for_replica_count = 2\n" in "\n".join(list(st.mysql.files(st.db.first()).values())), True)

def test_the_measurement_waits_for_the_replicas():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_mysql_semisync_proxysql, ctx)
    fill, wait, work = [str(call) for call in t.calls(ctx, "container")]
    t.eq(["WAIT_FOR_EXECUTED_GTID_SET('$held'" in one for one in [fill, wait, work]], [False, True, False])
