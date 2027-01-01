load("@testing", "t")
load("test.star", "tpcc_mysql_group_proxysql")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_mysql_group_proxysql, inputs = {})
    t.eq([st.mysql.count, st.mysql_replica.count, st.proxysql.count, st.balancer.count], [1, 2, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_mysql_group_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), "127.0.0.1:6033)" in str(call)], [True, True])

def test_the_journals_lie_on_a_disk_of_their_own():
    st = t.stand(tpcc_mysql_group_proxysql, inputs = {}, machines = {"db": {"vcpu": 52, "ram_gb": 416, "disks": {"data": 4092, "log": 2976}}})
    for one in [st.mysql, st.mysql_replica]:
        conf = one.files(one.first().machine)["/etc/mysql/conf.d/zz-stroppy.cnf"]
        t.eq([line in conf for line in ["innodb_log_group_home_dir = /var/lib/mysql-log\n", "log_bin = /var/lib/mysql-log/binlog\n", "innodb_redo_log_capacity = 262144M\n"]], [True, True, True])

def test_the_measurement_waits_for_the_replicas():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_mysql_group_proxysql, ctx)
    fill, wait, work = [str(call) for call in t.calls(ctx, "container")]
    t.eq(["WAIT_FOR_EXECUTED_GTID_SET('$held'" in one for one in [fill, wait, work]], [False, True, False])
