load("@testing", "t")
load("test.star", "tpcc_orioledb_pgbouncer")

def test_the_pooler_has_a_machine_of_its_own():
    st = t.stand(tpcc_orioledb_pgbouncer, inputs = {})
    t.eq([st.orioledb.count, st.pgbouncer.count, len(st.pooler.all())], [1, 1, 1])

def test_the_pool_follows_the_servers_machine():
    st = t.stand(tpcc_orioledb_pgbouncer, inputs = {})
    # The fixture's machine has 4 vCPU: the floor of the pool.
    t.eq("default_pool_size = 20\n" in st.pgbouncer.files(st.pooler.first())["/etc/pgbouncer/pgbouncer.ini"], True)

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_orioledb_pgbouncer, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, True])

def test_every_beta_has_its_image():
    for version in ["beta17-pg16", "beta18-pg18", "beta19-pg17"]:
        st = t.stand(tpcc_orioledb_pgbouncer, inputs = {"version": version})
        t.eq(st.orioledb.image, "orioledb/orioledb:" + version)
