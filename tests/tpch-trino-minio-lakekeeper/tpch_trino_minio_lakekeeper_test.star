load("@testing", "t")
load("test.star", "tpch_trino_minio_lakekeeper")

REPORT = json.encode({"metrics": {}, "errors": {"terminal_errors": 0}, "workload_reports": [
    {"kind": "tpch.s3_load", "status": "ok", "data": {"write_seconds": 12.5, "total_bytes": 4000}}]})

def test_the_stand():
    st = t.stand(tpch_trino_minio_lakekeeper, inputs = {})
    t.eq([len(r.all()) for r in [st.storage, st.engine, st.runner]], [4, 3, 1])
    t.eq([st.minio.count, st.trino.count, st.s3_engine.count], [4, 3, 3])

def test_every_node_leaves_room_for_what_shares_the_first():
    large = {"vcpu": 16, "ram_gb": 256}
    st = t.stand(tpch_trino_minio_lakekeeper, machines = {"engine": large})
    t.eq(["-Xmx202G" in st.trino.files(m)["/etc/trino/jvm.config"] for m in st.engine.all()], [True, True, True])

def test_loads_then_gathers_statistics_then_asks():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"mode": "pass"})
    t.run(tpch_trino_minio_lakekeeper, ctx)
    calls = [str(call["args"]) for call in t.calls(ctx, "container")]
    t.eq(["s3://warehouse" in calls[0], "--catalog-credential" in calls[0]], [True, False])
    t.eq(["ANALYZE lineitem" in calls[-2], "--query-timeout" in calls[-1], ":8080?" in calls[-1]], [True, True, True])

def test_no_span_for_every_read():
    st = t.stand(tpch_trino_minio_lakekeeper, inputs = {})
    t.eq("tracing.enabled" in st.trino.files(st.engine.first())["/etc/trino/config.properties"], False)

def test_the_whole_run_starts_from_the_report_of_the_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpch_trino_minio_lakekeeper, ctx)
    work = t.calls(ctx, "container")[-1]
    args = work["args"]
    t.eq([args[args.index("--mode") + 1], args[args.index("--load-report") + 1], "--catalog-uri" in args], ["full", "/stroppy/load.json", True])
    t.eq([work["files"]["/stroppy/load.json"], ":8080?" in str(work)], [REPORT, True])
