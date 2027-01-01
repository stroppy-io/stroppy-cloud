load("@test", "minutes")
load("@testing", "t")
load("stroppy/tpcc@v1", "values")
load("test.star", "tpcc_patroni")

def test_the_stand_is_what_the_test_says():
    st = t.stand(tpcc_patroni, inputs = {"warehouses": 100})
    t.eq([len(r.all()) for r in [st.db, st.quorum, st.front, st.runner]], [3, 3, 1, 1])
    t.eq([st.postgres.count, st.postgres_exporter.count, st.etcd.count, st.haproxy.count], [3, 3, 3, 1])

def test_the_proxy_writes_to_whoever_is_primary():
    st = t.stand(tpcc_patroni, inputs = {})
    text = list(st.haproxy.files(st.haproxy.first().machine).values())[0]
    t.eq("uri /primary" in text, True)

def test_the_settings_the_test_fixed_reach_the_server():
    st = t.stand(tpcc_patroni, inputs = {"sync": 2, "vus": 170})
    conf = st.postgres.files(st.db.first())["/etc/stroppy/postgresql.conf"]
    t.eq("max_connections = 200" in conf, True)

def test_the_journal_fits_a_large_machine():
    st = t.stand(tpcc_patroni, inputs = {"version": "18", "warehouses": 10000}, machines = {"db": {"vcpu": 52, "ram_gb": 208, "disks": {"data": 4092, "wal": 1302}}})
    conf = st.postgres.files(st.db.first())["/etc/stroppy/postgresql.conf"]
    t.eq([line in conf for line in ["wal_buffers = 256MB", "max_wal_size = 666624MB", "max_slot_wal_keep_size = 599961MB", "checkpoint_timeout = 1800", "io_workers = 13"]], [True] * 5)

def test_the_journal_lies_on_a_disk_of_its_own():
    st = t.stand(tpcc_patroni, inputs = {}, machines = {"db": {"vcpu": 8, "ram_gb": 32, "disks": {"data": 279, "wal": 93}}})
    first = st.db.first()
    text = st.postgres.files(first)["/etc/stroppy/patroni.yml"]
    t.eq("  basebackup:\n  - checkpoint: fast\n  - waldir: /var/lib/postgresql/wal/pg_wal" in text, True)
    t.eq("chown postgres:postgres /var/lib/postgresql/wal" in st.postgres.files(first)["/etc/stroppy/start.sh"], True)
    t.eq("max_wal_size = 47616MB" in st.postgres.files(first)["/etc/stroppy/postgresql.conf"], True)

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_waits_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_patroni, ctx)
    first, wait, second = t.calls(ctx, "container")
    t.eq("--no-steps" in first["args"], True)
    # Not by the clock: however far the load left them, both standbys hold it all.
    t.eq(["pg_stat_replication" in str(wait), ") < 2 LOOP" in str(wait), ":5000/" in str(wait)], [True, True, True])
    # A standby whose journal is gone never comes level: the wait says so at once.
    t.eq("wal_status = 'lost'" in str(wait), True)
    t.eq("--duration" in second["args"], True)

def test_every_major_has_its_image():
    for version in ["15", "16", "17", "18"]:
        st = t.stand(tpcc_patroni, inputs = {"version": version})
        t.eq("patroni:pg%s-" % version in st.postgres.image, True)

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_patroni, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, False, True])

def test_etcd_and_the_proxy_give_all_their_metrics():
    st = t.stand(tpcc_patroni, inputs = {})
    t.eq("metrics: extensive\n" in list(st.etcd.files(st.quorum.first()).values())[0], True)
    t.eq("option socket-stats\n" in list(st.haproxy.files(st.front.first()).values())[0], True)

PACED = json.encode({"errors": {}, "metrics": {"iteration_duration": {"percentiles": {"p99": 7200000}}}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {
    "tpm_c": 123000, "paced": True, "transactions": [{"name": "payment", "p99_ms": 9}, {"name": "new_order", "p90_ms": 12, "p99_ms": 41}], "pacing": {"ceiling_fraction": 0.95},
}}]})

def test_strict_terminals_warm_up_inside_the_measurement():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": PACED}, inputs = {"terminals": "strict", "warmup": minutes(30), "procedures": True})
    t.run(tpcc_patroni, ctx)
    fill, _, work = [" ".join(call["args"]) for call in t.calls(ctx, "container")]
    t.eq("--terminal-model strict --executor constant-vus" in fill, True)
    t.eq("--no-steps initialize_terminals,workload,delivery_results" in fill, True)
    t.eq("--steps initialize_terminals,workload,delivery_results" in work, True)
    t.eq("--terminal-model strict" in work and "--warmup 30m" in work, True)
    t.eq("--delivery-results /out/delivery.jsonl" in work, True)

def test_a_paced_run_answers_by_its_transactions():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": PACED}, inputs = {"terminals": "strict"})
    t.run(tpcc_patroni, ctx)
    got = {str(measure): value for measure, value in t.calls(ctx, "record")[0]["values"].items()}
    t.eq([got['<measure "%s">' % key] for key in ["tpmc", "response_p90_ms", "latency_p99_ms", "ceiling_percent"]], [123000, 12, 41, 95.0])

# What stroppy 6.8 writes for strict terminals: no transactions, no tpm_c, the
# rate in `pacing`; an iteration is a worker's whole life.
STRICT = json.encode({"errors": {"terminal_errors": 2}, "metrics": {
    "iteration_duration": {"count": 256, "bounds": [30000, 60000], "bucket_counts": [0, 0, 256], "percentiles": {"p99": 60000}},
    "tpcc_new_order_duration": {"count": 100, "bounds": [10, 20, 40], "bucket_counts": [50, 48, 2, 0], "percentiles": {"p99": 40}},
}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {
    "paced": True, "tpm_c": 0, "transactions": None, "pacing": {"measured_tpmc": 48712.6, "ceiling_fraction": 0.379, "transactions": [{"name": "new_order"}, {"name": "payment"}]},
    "terminal_model": {"statistics": {"transactions": [{"p90_seconds": 0.02}, {"p90_seconds": 0.01}]}},
}}]})

def test_strict_terminals_answer_by_their_pacing():
    got = {str(measure): value for measure, value in values(struct(data = json.decode(STRICT))).items()}
    t.eq([got['<measure "%s">' % key] for key in ["tpmc", "response_p90_ms", "ceiling_percent", "errors"]], [48712.6, 20.0, 37.9, 2])
    # The histogram holds the warm-up too: no number is better than that one.
    t.eq('<measure "latency_p99_ms">' in got, False)

def test_without_pauses_the_load_is_what_it_was():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"warmup": minutes(5)})
    t.run(tpcc_patroni, ctx)
    fill, _, work = [" ".join(call["args"]) for call in t.calls(ctx, "container")]
    t.eq("--terminal-model" in fill + work, False)
    t.eq("--steps warmup,workload" in work, True)
