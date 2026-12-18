load("@testing", "t")
load("tpcds.star", "step_benchmark", "step_load", "benchmark_values", "load_values", "report_incomplete", "tpcds")

def test_the_stand_puts_storage_engine_and_generator_apart():
    st = t.stand(tpcds, inputs = {})
    t.eq(len(st.storage.all()), 4)
    t.eq(len(st.engine.all()), 3)
    t.eq(len(st.runner.all()), 1)
    t.eq(st.trino.count, 3)
    t.eq(st.catalog.count, 1)
    # Every engine node and the generator call the storage through their own balancer.
    t.eq(st.s3_engine.count, 3)
    t.eq(st.s3_runner.count, 1)

def test_the_load_measures_come_from_the_load_contribution():
    values = load_values({"total_rows": 2608725, "total_bytes": 37164546, "write_seconds": 1.7, "tables": []})
    t.eq(sorted([v for v in values.values()]), sorted([2608725, 37164546, 1.7]))

def test_the_phase_durations_are_seconds():
    values = benchmark_values({"t_pt": 0.5, "t_tt": 0.25, "t_dm": 0.01})
    t.eq(sorted([v for v in values.values()]), [36.0, 900.0, 1800.0])

def test_every_storage_stands_up_under_the_scenario():
    for name in ["ceph", "garage", "minio", "s3r", "seaweedfs"]:
        st = t.stand(tpcds, inputs = {"storage": name})
        t.eq(len(st.storage.all()), 4)
        t.eq(st.create_bucket.count, 1)

def test_ranger_stands_before_trino():
    st = t.stand(tpcds, inputs = {})
    t.eq(st.ranger.count, 1)

_LOAD = json.encode({"schema": 4, "kind": "run", "status": "completed", "workload_reports": [
    {"kind": "tpcds.s3_load", "status": "ok", "data": {"tables": [{"name": "t%d" % n} for n in range(24)],
                                                      "total_rows": 2608725, "total_bytes": 37164546, "write_seconds": 1.7}}]})
_BENCH = json.encode({"schema": 4, "kind": "run", "status": "completed", "workload_reports": [
    {"kind": "tpcds.benchmark", "status": "ok", "data": {"t_pt": 0.01, "t_tt": 0.02, "t_dm": 0.005, "phases": [
        {"name": n, "status": "completed", "seconds": 1} for n in ["power", "throughput_1", "maintenance_1", "throughput_2", "maintenance_2"]]}}]})

def test_the_run_loads_then_benchmarks_on_trino_with_the_collector():
    ctx = t.fake_ctx(files = {"/ws/out/load.json": _LOAD, "/ws/out/benchmark.json": _BENCH}, inputs = {"scale_factor": 10},
                     collector = "http://127.0.0.1:4318")
    t.run(tpcds, ctx)
    loading, bench = t.calls(ctx, "container")
    t.eq(loading["args"][:2], ["run", "tpcds/s3"])
    t.eq("s3://warehouse/lakehouse" in loading["args"], True)
    t.eq(bench["args"][:5], ["run", "tpcds", "-d", "trino", "-D"])
    t.eq("--benchmark=true" in bench["args"], True)
    for call in [loading, bench]:
        t.eq("-f" in call["args"], True)
        t.eq("otlpExport" in call["files"]["/stroppy/config.json"], True)

def test_an_unfinished_phase_fails_the_run():
    broken = _BENCH.replace('"maintenance_2","seconds":1,"status":"completed"', '"maintenance_2","seconds":1,"status":"failed"')
    t.eq(broken != _BENCH, True)
    ctx = t.fake_ctx(files = {"/ws/out/load.json": _LOAD, "/ws/out/benchmark.json": broken}, inputs = {})
    t.failed(tpcds, ctx, report_incomplete)

def test_no_step_carries_a_plan():
    # A plan becomes a limit; TPC-DS at a large scale runs for days.
    ctx = t.fake_ctx(files = {"/ws/out/load.json": _LOAD, "/ws/out/benchmark.json": _BENCH}, inputs = {})
    t.run(tpcds, ctx)
    for call in t.calls(ctx, "container"):
        t.eq(call.get("expected"), None)
        t.eq(call.get("timeout"), None)
    for s in [step_load, step_benchmark]:
        t.eq(s.expected, None)
