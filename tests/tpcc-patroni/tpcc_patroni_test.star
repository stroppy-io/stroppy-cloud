load("@testing", "t")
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

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_waits_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_patroni, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)

def test_every_major_has_its_image():
    for version in ["15", "16", "17", "18"]:
        st = t.stand(tpcc_patroni, inputs = {"version": version})
        t.eq("patroni:pg%s-" % version in st.postgres.image, True)

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_patroni, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, True])

def test_etcd_and_the_proxy_give_all_their_metrics():
    st = t.stand(tpcc_patroni, inputs = {})
    t.eq("metrics: extensive\n" in list(st.etcd.files(st.quorum.first()).values())[0], True)
    t.eq("option socket-stats\n" in list(st.haproxy.files(st.front.first()).values())[0], True)
