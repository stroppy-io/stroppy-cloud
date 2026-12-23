load("@testing", "t")
load("test.star", "tpcc_postgres")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_one_server_and_the_load():
    st = t.stand(tpcc_postgres, inputs = {})
    t.eq([st.postgres.count, st.postgres_exporter.count, len(st.runner.all())], [1, 1, 1])

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_postgres, ctx)
    first, second = t.calls(ctx, "container")
    t.eq(["--no-steps" in first["args"], "--duration" in second["args"]], [True, True])

def test_the_exporter_asks_only_what_the_server_has():
    asked = {}
    for version in ["15", "18"]:
        st = t.stand(tpcc_postgres, inputs = {"version": version})
        t.eq("--extend.query-path=/etc/stroppy/queries.yaml" in st.postgres_exporter.cmd, True)
        queries = json.decode(st.postgres_exporter.files["/etc/stroppy/queries.yaml"])
        asked[version] = ["pg_stat_io" in queries, "pg_stat_wal" in queries]
    t.eq(asked, {"15": [False, True], "18": [True, True]})

def test_every_major_gets_the_settings_it_has():
    for version in ["15", "16", "17", "18"]:
        st = t.stand(tpcc_postgres, inputs = {"version": version})
        conf = st.postgres.files(st.db.first())["/etc/stroppy/postgresql.conf"]
        t.eq([st.postgres.image, "effective_io_concurrency = 64\n" in conf], ["postgres:" + version, version == "18"])

def test_the_transactions_move_into_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"errors": {}, "workload_reports": []})}, inputs = {"procedures": True})
    t.run(tpcc_postgres, ctx)
    t.eq(["tpcc/procs" in str(call) for call in t.calls(ctx, "container")], [True, True])
