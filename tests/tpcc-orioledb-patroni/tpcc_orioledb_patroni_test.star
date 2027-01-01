load("@testing", "t")
load("test.star", "tpcc_orioledb_patroni")

def test_the_stand_is_what_the_test_says():
    st = t.stand(tpcc_orioledb_patroni, inputs = {"warehouses": 100})
    t.eq([len(r.all()) for r in [st.db, st.quorum, st.front, st.runner]], [3, 3, 1, 1])
    t.eq([st.orioledb.count, st.orioledb_exporter.count, st.etcd.count, st.haproxy.count], [3, 3, 3, 1])

def test_the_proxy_writes_to_whoever_is_primary():
    st = t.stand(tpcc_orioledb_patroni, inputs = {})
    text = list(st.haproxy.files(st.haproxy.first().machine).values())[0]
    t.eq("uri /primary" in text, True)

def test_the_settings_the_test_fixed_reach_the_server():
    st = t.stand(tpcc_orioledb_patroni, inputs = {"sync": 2, "vus": 170})
    conf = st.orioledb.files(st.db.first())["/etc/stroppy/postgresql.conf"]
    t.eq("max_connections = 200" in conf, True)

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_waits_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_orioledb_patroni, ctx)
    first, wait, second = t.calls(ctx, "container")
    t.eq("--no-steps" in first["args"], True)
    # Not by the clock: however far the load left them, both standbys hold it all.
    t.eq(["pg_stat_replication" in str(wait), ") < 2 LOOP" in str(wait), ":5000/" in str(wait)], [True, True, True])
    # A standby whose journal is gone never comes level: the wait says so at once.
    t.eq("wal_status = 'lost'" in str(wait), True)
    t.eq("--duration" in second["args"], True)

def test_every_version_has_its_image():
    for version in ["beta19-pg16", "beta19-pg17", "beta19-pg18"]:
        st = t.stand(tpcc_orioledb_patroni, inputs = {"version": version})
        t.eq("/patroni:orioledb-%s-" % version in str(st.orioledb.image), True)

def test_patroni_starts_orioledb_the_way_upstream_tests_it():
    st = t.stand(tpcc_orioledb_patroni, machines = {"db": {"vcpu": 32, "ram_gb": 128}})
    files = st.orioledb.files(st.orioledb.first().machine)
    manager, server = files["/etc/stroppy/patroni.yml"], [text for path, text in files.items() if "main_buffers" in text][0]
    t.eq("bin_dir: /usr/local/bin\n" in manager, True)
    t.eq("CREATE EXTENSION IF NOT EXISTS orioledb;" in files["/etc/stroppy/init.sh"], True)
    t.eq(["orioledb.recovery_pool_size = 16" in server, "'orioledb,pg_stat_statements'" in server], [True, True])

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_orioledb_patroni, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, False, True])

def test_etcd_and_the_proxy_give_all_their_metrics():
    st = t.stand(tpcc_orioledb_patroni, inputs = {})
    t.eq("metrics: extensive\n" in list(st.etcd.files(st.quorum.first()).values())[0], True)
    t.eq("option socket-stats\n" in list(st.haproxy.files(st.front.first()).values())[0], True)

def test_the_journal_lies_on_a_disk_of_its_own():
    st = t.stand(tpcc_orioledb_patroni, inputs = {}, machines = {"db": {"vcpu": 52, "ram_gb": 416, "disks": {"data": 4092, "wal": 1302}}})
    files = st.orioledb.files(st.orioledb.first().machine)
    conf = files["/etc/stroppy/postgresql.conf"]
    t.eq([line in conf for line in ["max_wal_size = 666624MB", "max_slot_wal_keep_size = 599961MB", "checkpoint_timeout = 1800"]], [True] * 3)
    t.eq("- waldir: /var/lib/postgresql/wal/pg_wal" in files["/etc/stroppy/patroni.yml"], True)
