load("@testing", "t")
load("test.star", "tpcds_trino_s3r_lakekeeper")

REPORT = json.encode({"metrics": {}, "errors": {"terminal_errors": 0}, "workload_reports": [
    {"kind": "tpcds.s3_load", "status": "ok", "data": {"write_seconds": 12.5, "total_bytes": 4000}},
    {"kind": "tpcds.benchmark", "status": "ok", "data": {"t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_trino_s3r_lakekeeper, inputs = {})
    t.eq([len(r.all()) for r in [st.storage, st.meta, st.head, st.engine, st.runner]], [6, 3, 1, 3, 1])
    t.eq([st.s3r.count, st.trino.count, st.trino_worker.count, st.s3_engine.count], [6, 1, 3, 3])
    # Any one machine of the catalog may be lost.
    t.eq([st.catalog.count, st.postgres.count, st.etcd.count], [3, 3, 3])

def test_the_head_plans_and_the_workers_work():
    large = {"vcpu": 32, "ram_gb": 256}
    st = t.stand(tpcds_trino_s3r_lakekeeper, machines = {"engine": large})
    config, worker = st.trino.files(st.head.first())["/etc/trino/config.properties"], st.trino_worker.files(st.engine.first())
    t.eq(["coordinator=true" in config, "include-coordinator=false" in config], [True, True])
    t.eq(["coordinator=false" in worker["/etc/trino/config.properties"], "-Xmx204G" in worker["/etc/trino/jvm.config"]], [True, True])

def test_loads_then_gathers_statistics_then_asks():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"whole": False})
    t.run(tpcds_trino_s3r_lakekeeper, ctx)
    calls = [str(call["args"]) for call in t.calls(ctx, "container")]
    t.eq(["s3://warehouse" in calls[0], "--catalog-credential" in calls[0]], [True, False])
    t.eq(["ANALYZE store_sales" in calls[-2], "--mode" in calls[-1], ":8080?" in calls[-1]], [True, True, True])

def test_a_phase_is_its_own_time():
    # t_pt is the power phase taken once for each of the four streams.
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_trino_s3r_lakekeeper, ctx)
    got = {str(measure): value for measure, value in t.calls(ctx, "record")[-1]["values"].items()}
    t.eq([got['<measure "%s">' % key] for key in ["power_seconds", "throughput_seconds", "maintenance_seconds"]], [360.0, 720.0, 36.0])

def test_the_whole_run_starts_from_the_report_of_the_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_trino_s3r_lakekeeper, ctx)
    calls = t.calls(ctx, "container")
    args = calls[-1]["args"]
    t.eq(["--benchmark=true" in args, args[args.index("--load-report") + 1], "--catalog-uri" in args], [True, "/stroppy/load.json", True])
    # Only a load read back to the end counts, and stroppy gathers the statistics.
    t.eq([calls[-1]["files"]["/stroppy/load.json"], "verify" in str(calls[0]), "ANALYZE" in str(calls), "COMPUTE STATS" in str(calls)], [REPORT, False, False, False])
