load("@testing", "t")
load("test.star", "tpcc_mysql")

def test_the_copies_and_the_proxy_change_the_stand():
    for copies, machines in {"none": 1, "async": 3, "semi_sync": 3, "group": 3}.items():
        for proxy in [False, True]:
            st = t.stand(tpcc_mysql, inputs = {"copies": copies, "proxy": proxy})
            t.eq([len(st.db.all()), st.mysql.count, len(st.front.all())], [machines, 1, 1 if proxy else 0])

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_mysql, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("mysql" in first["args"], True)
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)

def test_a_commit_never_stops_waiting_for_its_replica():
    jobs = {copies: hasattr(t.stand(tpcc_mysql, inputs = {"copies": copies}), "mysql_semi_sync") for copies in ["async", "semi_sync"]}
    t.eq(jobs, {"async": False, "semi_sync": True})

def test_every_counter_of_the_server_is_on():
    st = t.stand(tpcc_mysql, inputs = {"copies": "async"})
    conf = "\n".join(list(st.mysql.files(st.db.first()).values()))
    t.eq(["innodb_monitor_enable = all" in conf, "--collect.perf_schema.eventsstatements" in st.mysql_exporter.cmd], [True, True])
