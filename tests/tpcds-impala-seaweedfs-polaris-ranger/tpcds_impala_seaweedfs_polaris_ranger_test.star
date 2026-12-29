load("@testing", "t")
load("test.star", "tpcds_impala_seaweedfs_polaris_ranger")

REPORT = json.encode({"metrics": {}, "errors": {"terminal_errors": 0}, "workload_reports": [
    {"kind": "tpcds.s3_load", "status": "ok", "data": {"write_seconds": 12.5, "total_bytes": 4000}},
    {"kind": "tpcds.benchmark", "status": "ok", "data": {"t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_impala_seaweedfs_polaris_ranger, inputs = {})
    t.eq([len(r.all()) for r in [st.storage, st.engine, st.runner]], [4, 3, 1])
    t.eq([st.seaweedfs.count, st.impala.count, st.s3_engine.count], [4, 3, 3])

def test_every_node_leaves_room_for_what_shares_the_first():
    large = {"vcpu": 16, "ram_gb": 256}
    st = t.stand(tpcds_impala_seaweedfs_polaris_ranger, machines = {"engine": large})
    flags = [st.impala.cmd(m) for m in st.engine.all()]
    t.eq(["-mem_limit=220gb" in one for one in flags], [True, True, True])

def test_loads_then_gathers_statistics_then_asks():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"whole": False})
    t.run(tpcds_impala_seaweedfs_polaris_ranger, ctx)
    calls = [str(call["args"]) for call in t.calls(ctx, "container")]
    t.eq(["s3a://warehouse" in calls[0], "--catalog-credential" in calls[0]], [True, True])
    t.eq(["COMPUTE STATS store_sales" in calls[-2], "--mode" in calls[-1], ":21050/" in calls[-1]], [True, True, True])

def test_the_whole_run_starts_from_the_report_of_the_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_impala_seaweedfs_polaris_ranger, ctx)
    calls = t.calls(ctx, "container")
    args = calls[-1]["args"]
    t.eq(["--benchmark=true" in args, args[args.index("--load-report") + 1], "--catalog-uri" in args], [True, "/stroppy/load.json", True])
    # Only a load read back to the end counts, and stroppy gathers the statistics.
    t.eq([calls[-1]["files"]["/stroppy/load.json"], "verify" in str(calls[0]), "ANALYZE" in str(calls), "COMPUTE STATS" in str(calls)], [REPORT, False, False, False])

def test_queries_at_once_share_the_memory():
    large = {"vcpu": 16, "ram_gb": 256}
    shares = []
    for inputs in [{"whole": False}, {"streams": 4}]:
        st = t.stand(tpcds_impala_seaweedfs_polaris_ranger, machines = {"engine": large}, inputs = inputs)
        line = str(st.impala.cmd(st.engine.first()))
        limit = int(line.partition("-mem_limit=")[2].partition("gb")[0])
        shares.append(int(line.partition(",mem_limit=")[2].partition("mb")[0]) * (1 if inputs == {"whole": False} else 4) * 100 // ((limit - 16) * 1024))
    t.eq([89 <= share and share <= 90 for share in shares], [True, True])
