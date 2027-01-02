load("@testing", "t")
load("test.star", "tpch_impala_minio_lakekeeper")

REPORT = json.encode({"metrics": {}, "errors": {"terminal_errors": 0}, "workload_reports": [
    {"kind": "tpch.s3_load", "status": "ok", "data": {"write_seconds": 12.5, "total_bytes": 4000}}]})

def test_the_stand():
    st = t.stand(tpch_impala_minio_lakekeeper, inputs = {})
    t.eq([len(r.all()) for r in [st.storage, st.meta, st.head, st.engine, st.runner]], [6, 3, 1, 3, 1])
    t.eq([st.minio.count, st.impala.count, st.impala_worker.count, st.s3_engine.count], [6, 1, 3, 3])
    # Any one machine of the catalog may be lost.
    t.eq([st.catalog.count, st.postgres.count, st.etcd.count], [3, 3, 3])

def test_the_head_plans_and_the_workers_work():
    large = {"vcpu": 32, "ram_gb": 256}
    st = t.stand(tpch_impala_minio_lakekeeper, machines = {"engine": large})
    worker = st.impala_worker.cmd(st.engine.first())
    t.eq(["-is_executor=false" in st.impala.cmd(st.head.first()), "-is_coordinator=false" in worker, "-mem_limit=230gb" in worker, "-scratch_dirs=/scratch" in worker], [True, True, True, True])

def test_loads_then_gathers_statistics_then_asks():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"mode": "pass"})
    t.run(tpch_impala_minio_lakekeeper, ctx)
    calls = [str(call["args"]) for call in t.calls(ctx, "container")]
    t.eq(["s3a://warehouse" in calls[0], "--catalog-credential" in calls[0]], [True, False])
    t.eq("--no-steps" in calls[0] and "verify" in calls[0], True)
    t.eq(["COMPUTE STATS lineitem" in calls[-2], "--query-timeout" in calls[-1], ":21050/" in calls[-1]], [True, True, True])

def test_a_daemon_starts_over_the_storage():
    st = t.stand(tpch_impala_minio_lakekeeper, inputs = {})
    site = st.impala.files(st.head.first())["/opt/impala/conf/core-site.xml"]
    t.eq("<name>fs.defaultFS</name><value>s3a://warehouse</value>" in site, True)

def test_stroppy_finds_its_catalog_by_name():
    st = t.stand(tpch_impala_minio_lakekeeper, inputs = {})
    site = st.impala.files(st.head.first())["/opt/impala/conf/hive-site.xml"]
    t.eq(["iceberg.catalog.tpch_rest.uri" in site, "iceberg.catalog.tpcds_rest.uri" in site], [True, True])

def test_the_whole_run_starts_from_the_report_of_the_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpch_impala_minio_lakekeeper, ctx)
    work = t.calls(ctx, "container")[-1]
    args = work["args"]
    t.eq([args[args.index("--mode") + 1], args[args.index("--load-report") + 1], "--catalog-uri" in args], ["full", "/stroppy/load.json", True])
    t.eq([work["files"]["/stroppy/load.json"], ":21050/default" in str(work)], [REPORT, True])

def test_queries_at_once_share_the_memory():
    def share(size, inputs):
        st = t.stand(tpch_impala_minio_lakekeeper, machines = {"engine": size, "head": size}, inputs = inputs)
        # A worker's JVM takes 4 GB of its limit.
        limit = int(str(st.impala_worker.cmd(st.engine.first())).partition("-mem_limit=")[2].partition("gb")[0]) - 4
        most = st.impala.files(st.head.first())["/opt/impala/conf/llama-site.xml"].partition("max-query-mem-limit.root.default</name><value>")[2].partition("<")[0]
        return (limit << 30) / int(most)

    large, small = {"vcpu": 16, "ram_gb": 256}, {"vcpu": 8, "ram_gb": 32}
    t.eq([share(large, {"mode": "pass"}), share(large, {"mode": "full", "scale_factor": 30})], [1.0, 4.0])
    # A small node lets in fewer at once: the largest queries are given 8 GB of it.
    t.eq(share(small, {"mode": "full", "scale_factor": 30}) < 4, True)
