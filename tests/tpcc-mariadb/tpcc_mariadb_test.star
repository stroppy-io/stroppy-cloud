load("@testing", "t")
load("test.star", "tpcc_mariadb")

def test_the_copies_and_the_proxy_change_the_stand():
    for copies, machines in {"none": 1, "async": 3, "semi_sync": 3, "galera": 3}.items():
        for proxy in ["none", "proxysql", "maxscale"]:
            st = t.stand(tpcc_mariadb, inputs = {"copies": copies, "proxy": proxy})
            t.eq([len(st.db.all()), st.mariadb.count, len(st.front.all())], [machines, 1, 0 if proxy == "none" else 1])

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_mariadb, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("mysql" in first["args"], True)
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)

def test_the_server_times_its_statements():
    st = t.stand(tpcc_mariadb, inputs = {})
    conf = "\n".join(list(st.mariadb.files(st.db.first()).values()))
    t.eq(["plugin_load_add = query_response_time" in conf, "--collect.info_schema.tablestats" in st.mariadb_exporter.cmd], [True, True])
