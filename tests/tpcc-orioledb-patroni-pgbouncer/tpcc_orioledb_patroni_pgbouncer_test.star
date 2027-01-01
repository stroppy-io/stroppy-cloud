load("@testing", "t")
load("test.star", "tpcc_orioledb_patroni_pgbouncer")

def test_the_stand_is_what_the_test_says():
    st = t.stand(tpcc_orioledb_patroni_pgbouncer, inputs = {"warehouses": 100})
    t.eq([len(r.all()) for r in [st.db, st.quorum, st.entry, st.runner]], [3, 3, 2, 1])
    t.eq([st.orioledb.count, st.orioledb_exporter.count, st.etcd.count, st.haproxy.count, st.pgbouncer.count, st.balancer.count], [3, 3, 3, 2, 2, 1])

def test_the_proxy_writes_to_whoever_is_primary():
    st = t.stand(tpcc_orioledb_patroni_pgbouncer, inputs = {})
    text = list(st.haproxy.files(st.haproxy.first().machine).values())[0]
    t.eq("uri /primary" in text, True)

def test_the_poolers_share_the_connections_the_database_machine_takes():
    sizes = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 1302, "wal": 465}}, "entry": {"vcpu": 8, "ram_gb": 16}}
    st = t.stand(tpcc_orioledb_patroni_pgbouncer, machines = sizes)
    first, last = [one.files(st.entry.first())["/etc/pgbouncer/pgbouncer.ini"] for one in [st.pgbouncer, getattr(st, "pgbouncer_4")]]
    # 128 for 32 cores, over four processes on each of two machines.
    t.eq(["default_pool_size = 16\n" in first, "default_pool_size = 16\n" in last, "listen_port = 6435\n" in last, "host=127.0.0.1 port=5000" in last], [True] * 4)

def test_the_journal_lies_on_a_disk_of_its_own():
    st = t.stand(tpcc_orioledb_patroni_pgbouncer, machines = {"db": {"vcpu": 52, "ram_gb": 416, "disks": {"data": 4092, "wal": 1302}}})
    files = st.orioledb.files(st.orioledb.first().machine)
    conf, manager = files["/etc/stroppy/postgresql.conf"], files["/etc/stroppy/patroni.yml"]
    t.eq([line in conf for line in ["max_wal_size = 666624MB", "max_slot_wal_keep_size = 599961MB", "bgwriter_delay = 10ms", "bgwriter_lru_maxpages = 1000"]], [True] * 4)
    t.eq("- waldir: /var/lib/postgresql/wal/pg_wal" in manager, True)

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_waits_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_orioledb_patroni_pgbouncer, ctx)
    first, wait, second = t.calls(ctx, "container")
    t.eq("--no-steps" in first["args"], True)
    # Not by the clock: however far the load left them, both standbys hold it all.
    t.eq(["pg_stat_replication" in str(wait), ") < 2 LOOP" in str(wait), ":5000/" in str(wait)], [True, True, True])
    # A standby whose journal is gone never comes level: the wait says so at once.
    t.eq("wal_status = 'lost'" in str(wait), True)
    t.eq("--duration" in second["args"], True)
    # The rows go past the pooler, the transactions through it.
    t.eq([":5000/" in str(first), "127.0.0.1:6432/" in str(second)], [True, True])

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_orioledb_patroni_pgbouncer, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, False, True])
