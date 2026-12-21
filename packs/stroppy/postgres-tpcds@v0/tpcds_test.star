load("@testing", "t")
load("stroppy/picodata@v0/picodata.star", "script_needs_26")
load("tpcds.star", "tpcds_picodata", "tpcds", "tpcds_benchmark", "tpcds_benchmark_orioledb", "benchmark_streams_shape",
     "tpcds_queries_greenplum", "tpcds_benchmark_cloudberry", "tpcds_greenplum")
load("stroppy/std@v0/workload.star", report_file = "report")

def test_the_benchmark_opens_one_session_per_stream():
    t.eq(len(t.stand(tpcds_benchmark, inputs = {"scale_factor": 1.0}).runner.all()), 1)

# OrioleDB keeps more on its data disk than its tables. With the volume the
# other engines take at SF1 (5 GB, an 8 GB disk) the benchmark filled the
# disk at 85 % of its run; on a 32 GB disk the same run finished. So the
# engine asks for four times the volume.
def test_orioledb_asks_four_times_the_data_volume():
    st = t.stand(tpcds_benchmark_orioledb, inputs = {"scale_factor": 1}, machines = {"db": {"vcpu": 8, "ram_gb": 32, "disks": {"data": 19}}})
    t.refused(tpcds_benchmark_orioledb, st, "disk_below_need")
    st = t.stand(tpcds_benchmark_orioledb, inputs = {"scale_factor": 1}, machines = {"db": {"vcpu": 8, "ram_gb": 32, "disks": {"data": 20}}})
    t.eq(st.db.first().disk("data").gb, 20.0)

def test_refuses_an_odd_or_short_benchmark():
    st = t.bind(tpcds_benchmark, inputs = {"streams": 3})
    t.refused(tpcds_benchmark, st, benchmark_streams_shape)

# The benchmark sequence owns its schedule too: stroppy runs one iteration
# on one worker, and refuses a run with VUs of its own.
def test_the_benchmark_passes_no_schedule_of_its_own():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcds", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"scale_factor": 1.0})
    t.run(tpcds_benchmark, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq([a for a in args if a in ["--executor", "--vus", "--iterations", "--duration", "--refresh-set"]], [])
    t.eq("--mode=benchmark" in args, True)
    t.eq("--streams=4" in args, True)

# A fresh benchmark load starts at refresh set 1 and stroppy refuses another:
# the sequence asks for none. The legacy pass, which may continue existing
# data, does.
def test_the_benchmark_asks_for_no_refresh_set():
    t.eq("refresh_set" in [f.key for f in tpcds_benchmark.inputs], False)
    t.eq("refresh_set" in [f.key for f in tpcds.inputs], True)

# A parallel query shares its hash tables through /dev/shm: Docker's 64 MB
# ended the benchmark's power test on the cloud ("could not resize shared
# memory segment ... No space left on device", SQLSTATE 53100). The server's
# cap holds four streams' work_mem, in both topologies.
def test_the_server_shares_memory_enough_for_parallel_queries():
    plain = t.stand(tpcds_benchmark, inputs = {"scale_factor": 1.0})
    t.eq(plain.postgres.shm_size_mb >= 1024, True)
    ha = t.stand(tpcds_benchmark, inputs = {"scale_factor": 1.0, "ha": "patroni", "replicas": 1, "etcd_nodes": "1"})
    t.eq(ha.postgres.shm_size_mb >= 1024, True)

# A run reads the report without what no measure needs — the histogram of
# every stream and the rows every query returned — and saves stroppy's own
# file whole: a full benchmark's report is larger than an activity may answer
# (the TPC-H full one is 24 MB, 71 KB without them).
def test_the_report_is_read_without_its_series_and_saved_whole():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcds", "status": "completed",
                          "measurement_seconds": 30,
                          "metrics": {"q1_duration": {"average": 1.5, "count": 4, "series": [{"a": 1}]}},
                          "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"scale_factor": 1.0})
    t.run(tpcds_benchmark, ctx)
    t.eq(t.calls(ctx, "file.read")[-1]["omit"], [
        "metrics.*.series",
        "workload_reports.*.data.runs.*.*.streams.*.queries.*.rows",
    ])
    saves = [c for c in t.calls(ctx, "save") if str(c["file"]) == str(report_file)]
    t.eq([(c["path"], c.get("content")) for c in saves], [("/ws/out/report.json", None)])

# Picodata 25.3 cannot run it with stroppy 6.7.1; 26.1 can.
def test_picodata_25_3_is_refused():
    t.refused(tpcds_picodata, t.bind(tpcds_picodata, inputs = {"scale_factor": 0.1, "version": "25.3"}), script_needs_26)

# The MPP engines run the 99 queries once and the benchmark sequence, as the
# single-node engines do: their legacy pass only fills a fixed window.
def test_mpp_runs_the_queries_once_and_the_benchmark():
    t.eq([f.default for f in tpcds_queries_greenplum.inputs if f.key == "streams"], [1])
    t.eq([f.default for f in tpcds_benchmark_cloudberry.inputs if f.key == "streams"], [4])
    st = t.bind(tpcds_benchmark_cloudberry, inputs = {"streams": 3})
    t.refused(tpcds_benchmark_cloudberry, st, benchmark_streams_shape)
