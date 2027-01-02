load("@testing", "t")
load("test.star", "tpcds_impala_garage_polaris_ranger")

REPORT = json.encode({"metrics": {}, "errors": {"terminal_errors": 0}, "workload_reports": [
    {"kind": "tpcds.s3_load", "status": "ok", "data": {"write_seconds": 12.5, "total_bytes": 4000}},
    {"kind": "tpcds.benchmark", "status": "ok", "data": {"t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_impala_garage_polaris_ranger, inputs = {})
    t.eq([len(r.all()) for r in [st.storage, st.meta, st.head, st.engine, st.runner]], [6, 3, 1, 3, 1])
    t.eq([st.garage.count, st.impala.count, st.impala_worker.count, st.s3_engine.count], [6, 1, 3, 3])
    # Any one machine of the catalog may be lost.
    t.eq([st.catalog.count, st.postgres.count, st.etcd.count], [3, 3, 3])
    # Garage refuses an upload with the checksum an AWS SDK adds by default.
    t.eq(st.catalog.env(st.meta.first())["AWS_REQUEST_CHECKSUM_CALCULATION"], "WHEN_REQUIRED")

def test_the_head_plans_and_the_workers_work():
    large = {"vcpu": 32, "ram_gb": 256}
    st = t.stand(tpcds_impala_garage_polaris_ranger, machines = {"engine": large})
    worker = st.impala_worker.cmd(st.engine.first())
    t.eq(["-is_executor=false" in st.impala.cmd(st.head.first()), "-is_coordinator=false" in worker, "-mem_limit=230gb" in worker, "-scratch_dirs=/scratch" in worker], [True, True, True, True])

def test_loads_then_gathers_statistics_then_asks():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"whole": False})
    t.run(tpcds_impala_garage_polaris_ranger, ctx)
    calls = [str(call["args"]) for call in t.calls(ctx, "container")]
    t.eq(["s3a://warehouse" in calls[0], "--catalog-credential" in calls[0]], [True, True])
    t.eq(["COMPUTE STATS store_sales" in calls[-2], "--mode" in calls[-1], ":21050/" in calls[-1]], [True, True, True])

def test_the_whole_run_starts_from_the_report_of_the_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_impala_garage_polaris_ranger, ctx)
    calls = t.calls(ctx, "container")
    args = calls[-1]["args"]
    t.eq(["--benchmark=true" in args, args[args.index("--load-report") + 1], "--catalog-uri" in args], [True, "/stroppy/load.json", True])
    # Only a load read back to the end counts, and stroppy gathers the statistics.
    t.eq([calls[-1]["files"]["/stroppy/load.json"], "verify" in str(calls[0]), "ANALYZE" in str(calls), "COMPUTE STATS" in str(calls)], [REPORT, False, False, False])

def test_queries_at_once_share_the_memory():
    def share(size, inputs):
        st = t.stand(tpcds_impala_garage_polaris_ranger, machines = {"engine": size, "head": size}, inputs = inputs)
        # A worker's JVM takes 4 GB of its limit.
        limit = int(str(st.impala_worker.cmd(st.engine.first())).partition("-mem_limit=")[2].partition("gb")[0]) - 4
        most = st.impala.files(st.head.first())["/opt/impala/conf/llama-site.xml"].partition("max-query-mem-limit.root.default</name><value>")[2].partition("<")[0]
        return (limit << 30) / int(most)

    large, small = {"vcpu": 16, "ram_gb": 256}, {"vcpu": 8, "ram_gb": 32}
    t.eq([share(large, {"whole": False}), share(large, {"streams": 4})], [1.0, 4.0])
    # A small node lets in fewer at once: the largest queries are given 8 GB of it.
    t.eq(share(small, {"streams": 4}) < 4, True)

def test_the_catalog_tells_its_clients_to_bring_their_own_keys():
    made = json.decode(t.stand(tpcds_impala_garage_polaris_ranger, inputs = {}).catalog_warehouse.env["CATALOG"])["catalog"]
    t.eq(made["properties"]["header.X-Iceberg-Access-Delegation"], "none")
