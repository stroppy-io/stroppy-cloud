load("@testing", "t")
load("test.star", "tpch_orioledb_patroni_pgbouncer")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_orioledb_patroni_pgbouncer, inputs = {})
    t.eq([st.orioledb.count, st.etcd.count, st.haproxy.count, st.pgbouncer.count, st.balancer.count], [3, 3, 2, 2, 1])

def test_the_load_goes_to_the_pooler():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_orioledb_patroni_pgbouncer, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", "127.0.0.1:6432/" in str(call)], [True, True])

def test_the_server_takes_the_whole_pool():
    st = t.stand(tpch_orioledb_patroni_pgbouncer, machines = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 1302}}})
    number = lambda text, name: int(text.partition(name + " = ")[2].partition("\n")[0])
    lent = number(st.pgbouncer.files(st.entry.first())["/etc/pgbouncer/pgbouncer.ini"], "max_db_connections")
    t.eq(number(st.orioledb.files(st.db.first())["/etc/stroppy/postgresql.conf"], "max_connections") > 2 * lent, True)
