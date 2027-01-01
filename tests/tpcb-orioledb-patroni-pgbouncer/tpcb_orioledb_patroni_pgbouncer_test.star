load("@testing", "t")
load("test.star", "tpcb_orioledb_patroni_pgbouncer")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_orioledb_patroni_pgbouncer, inputs = {})
    t.eq([st.orioledb.count, st.etcd.count, st.haproxy.count, st.pgbouncer.count, st.balancer.count], [3, 3, 2, 2, 1])

def test_the_load_goes_to_the_pooler():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_orioledb_patroni_pgbouncer, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), "127.0.0.1:6432/" in str(call)], [True, True])

def test_the_server_takes_the_whole_pool():
    st = t.stand(tpcb_orioledb_patroni_pgbouncer, machines = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 1302}}})
    number = lambda text, name: int(text.partition(name + " = ")[2].partition("\n")[0])
    lent = number(st.pgbouncer.files(st.entry.first())["/etc/pgbouncer/pgbouncer.ini"], "max_db_connections")
    t.eq(number(st.orioledb.files(st.db.first())["/etc/stroppy/postgresql.conf"], "max_connections") > 2 * lent, True)
