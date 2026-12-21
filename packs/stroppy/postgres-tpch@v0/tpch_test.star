load("@testing", "t")
load("stroppy/picodata@v0/picodata.star", "motion_rows_too_many", "script_needs_26")
load("stroppy/std@v0/runs.star", "runs")
load("stroppy/std@v0/workload.star", "runner_failed")
load("tpch.star", "tpch", "tpch_picodata", "tpch_greenplum", "tpch_full_greenplum", "tpch_full", "tpch_power", "tpch_throughput", "power_seconds", "throughput_seconds", "qphh", "min_streams", "streams_too_few", "ineligible_scale")

def test_the_tpc_h_minimum_streams():
    t.eq(min_streams(1.0), 2)
    t.eq(min_streams(100.0), 5)
    t.eq(min_streams(0.01), 0)   # no minimum outside the standard factors

def test_power_needs_one_worker_and_full_the_stream_sessions():
    t.eq(len(t.stand(tpch_power, inputs = {"scale_factor": 1.0}).runner.all()), 1)
    t.eq(len(t.stand(tpch_full, inputs = {"scale_factor": 1.0}).runner.all()), 1)

def test_refuses_too_few_streams_for_the_scale_factor():
    st = t.bind(tpch_full, inputs = {"scale_factor": 10.0, "streams": 2})
    t.refused(tpch_full, st, streams_too_few)

# The Greenplum family has no unlogged tables: its TPC-H does not ask for
# them, while PostgreSQL's does. Refresh functions run on both (stroppy 6.7
# keeps orders and lineitem as heap tables there).
def test_the_family_runs_refresh_functions_without_unlogged_tables():
    postgres = [f.key for f in tpch.inputs]
    greenplum = [f.key for f in tpch_greenplum.inputs]
    for key in ["refresh_functions", "pg_unlogged"]:
        t.eq(key in postgres, True)
    t.eq("refresh_functions" in greenplum, True)
    t.eq("pg_unlogged" in greenplum, False)

REPORT = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpch/tx", "status": "completed",
                      "measurement_seconds": 30, "metrics": {}, "errors": {}})

# A named mode owns its schedule: stroppy fixes the workers and the
# iterations, and refuses a run that brings its own, so the run passes no
# executor, VUs, iterations, duration or step filter. The legacy pass keeps
# its scenario.
def test_a_named_mode_passes_no_schedule_of_its_own():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 1.0})
    t.run(tpch_power, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq([a for a in args if a in ["--executor", "--vus", "--iterations", "--duration", "--steps", "--no-steps"]], [])
    t.eq("--mode=power" in args, True)
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 1.0})
    t.run(tpch, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq(args[args.index("--executor") + 1], "constant-vus")
    t.eq(args[args.index("--vus") + 1], "8")

# The Greenplum family runs the full schedule at a standard scale factor,
# with its throughput streams and without unlogged tables.
def test_the_family_runs_the_full_schedule():
    keys = [f.key for f in tpch_full_greenplum.inputs]
    t.eq("streams" in keys, True)
    t.eq("pg_unlogged" in keys, False)
    t.bind(tpch_full_greenplum, inputs = {"scale_factor": 1.0})
    t.refused(tpch_full_greenplum, t.bind(tpch_full_greenplum, inputs = {"scale_factor": 0.5}), ineligible_scale)

# The full benchmark reports QphH@SF at a standard scale factor only: stroppy
# refuses another one, and so does the test before anything is bound. The
# minimum streams follow stroppy's table: none below a standard factor.
def test_full_needs_a_standard_scale_factor():
    for factor in [1.0, 10.0, 30.0, 100.0, 300.0, 1000.0, 3000.0, 10000.0]:
        t.eq(t.stand(tpch_full, inputs = {"scale_factor": factor}).db.count, 1)
    t.refused(tpch_full, t.bind(tpch_full, inputs = {"scale_factor": 0.5}), ineligible_scale)
    t.eq(min_streams(0.5), 0)
    t.eq(min_streams(10.0), 3)
    t.refused(tpch_full, t.bind(tpch_full, inputs = {"scale_factor": 10.0, "streams": 2}), streams_too_few)
    t.eq(t.stand(tpch_power, inputs = {"scale_factor": 10.0, "streams": 1}).db.count, 1)

# A named mode always loads: stroppy insists on refresh set 1, so no mode
# asks for another.
def test_no_named_mode_asks_for_a_refresh_set():
    for test in [tpch_power, tpch_full, tpch_throughput]:
        t.eq("refresh_set" in [f.key for f in test.inputs], False)

# TPC-H moves the rows of its largest relation through memory: a scale the
# machine cannot hold is refused before anything is bound, in words.
def test_picodata_refuses_a_scale_its_memory_cannot_move():
    t.refused(tpch_picodata, t.bind(tpch_picodata, inputs = {"scale_factor": 10.0}), motion_rows_too_many)
    t.eq(t.stand(tpch_picodata, inputs = {"scale_factor": 0.001}).db.count, 1)

# A full benchmark's report carries the rows every query returned: the bulk
# of its 24 MB. The run reads the report without them and still finds the
# seconds of the selected run's tests and its QphH@SF.
def test_the_full_benchmark_reads_its_tests_seconds_without_the_query_rows():
    rows = [["16.3490673189313752", "Supplier#000008390"]] * 20
    test = {"complete": True, "measurement_seconds": 60, "streams": [{"id": 0, "queries": [{"name": "q1", "seconds": 0.2, "failed": False, "rows": rows}]}]}
    report = json.encode({
        "schema": 4, "kind": "run", "id": "x", "workload": "tpch/tx", "status": "completed",
        "measurement_seconds": 30, "metrics": {}, "errors": {},
        "workload_reports": [{"kind": "tpch.benchmark", "schema": 1, "status": "ok", "data": {
            "selected_run": 1, "qphh_at_size": 12.5, "runs": [{"number": 1, "power": test, "throughput": test}]}}]})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"scale_factor": 1.0})

    t.run(tpch_full, ctx)

    t.eq(t.calls(ctx, "file.read")[-1]["omit"], [
        "metrics.*.series",
        "workload_reports.*.data.runs.*.*.streams.*.queries.*.rows",
    ])
    values = t.calls(ctx, "record")[-1]["values"]
    t.eq(values.get(power_seconds), 60)
    t.eq(values.get(throughput_seconds), 60)
    t.eq(values.get(qphh), 12.5)


# A query workload fails queries, not iterations: the error-rate bound reads
# the failed share of whichever stroppy counted, so a TPC-H power pass with
# a tenth of its queries failed exceeds a five-percent bound.
def test_the_error_rate_counts_failed_queries():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpch/tx", "status": "completed_with_errors",
                          "measurement_seconds": 30,
                          "metrics": {"run_query_operations_total": {"total": 220}},
                          "errors": {"failed_queries": 22}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"scale_factor": 1.0, "runs": [
        {"name": "power", "thresholds": {"error_rate": 0.05}}]})
    t.failed(tpch_power, ctx, runs.threshold_exceeded)

# A report stroppy wrote for a failed or canceled run is no result, even if
# the container's exit did not say so.
def test_a_failed_report_fails_the_run():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpch/tx", "status": "failed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"scale_factor": 1.0})
    t.failed(tpch_power, ctx, runner_failed)

# Picodata 25.3 cannot load TPC-H: it refuses a date for a timestamptz
# parameter ('1996-01-02' is not a valid timestamptz, stroppy 6.7.1 on
# 25.3.8); 26.1 loads it. TPC-C runs on both.
def test_picodata_25_3_refuses_tpc_h():
    t.refused(tpch_picodata, t.bind(tpch_picodata, inputs = {"scale_factor": 0.1, "version": "25.3"}), script_needs_26)
    t.stand(tpch_picodata, inputs = {"scale_factor": 0.1, "version": "26.1"})
