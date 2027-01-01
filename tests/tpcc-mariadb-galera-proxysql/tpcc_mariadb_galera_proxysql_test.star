load("@testing", "t")
load("test.star", "tpcc_mariadb_galera_proxysql")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_mariadb_galera_proxysql, inputs = {})
    t.eq([st.mariadb.count, st.mariadb_replica.count, st.proxysql.count, st.balancer.count], [1, 2, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_mariadb_galera_proxysql, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), "127.0.0.1:6033)" in str(call)], [True, True])

def test_the_journals_lie_on_a_disk_of_their_own():
    st = t.stand(tpcc_mariadb_galera_proxysql, inputs = {}, machines = {"db": {"vcpu": 52, "ram_gb": 416, "disks": {"data": 4092, "log": 2976}}})
    for one in [st.mariadb, st.mariadb_replica]:
        conf = one.files(one.first().machine)["/etc/mysql/conf.d/zz-stroppy.cnf"]
        t.eq([line in conf for line in ["innodb_log_group_home_dir = /var/lib/mysql-log\n", "log_bin = /var/lib/mysql-log/binlog\n", "innodb_log_file_size = 262144M\n"]], [True, True, True])
