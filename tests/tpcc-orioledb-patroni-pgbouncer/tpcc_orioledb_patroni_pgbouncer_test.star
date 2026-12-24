load("@testing", "t")
load("test.star", "tpcc_orioledb_patroni_pgbouncer")

def test_the_stand_is_what_the_test_says():
    st = t.stand(tpcc_orioledb_patroni_pgbouncer, inputs = {"warehouses": 100})
    t.eq([len(r.all()) for r in [st.db, st.quorum, st.front, st.pooler, st.runner]], [3, 3, 1, 1, 1])
    t.eq([st.orioledb.count, st.orioledb_exporter.count, st.etcd.count, st.haproxy.count, st.pgbouncer.count], [3, 3, 3, 1, 1])

def test_the_proxy_writes_to_whoever_is_primary():
    st = t.stand(tpcc_orioledb_patroni_pgbouncer, inputs = {})
    text = list(st.haproxy.files(st.haproxy.first().machine).values())[0]
    t.eq("uri /primary" in text, True)

def test_the_pool_follows_the_database_machine():
    st = t.stand(tpcc_orioledb_patroni_pgbouncer, machines = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 1302}}})
    t.eq("default_pool_size = 128\n" in st.pgbouncer.files(st.pooler.first())["/etc/pgbouncer/pgbouncer.ini"], True)

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_waits_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_orioledb_patroni_pgbouncer, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)
    # The rows go past the pooler, the transactions through it.
    t.eq([":6432/" in str(first), ":6432/" in str(second)], [False, True])

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_orioledb_patroni_pgbouncer, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, True])
