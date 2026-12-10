load("@testing", "t")
load("tpcds.star", "tpcds", "tpcds_benchmark", "benchmark_streams_shape")

def test_the_benchmark_opens_one_session_per_stream():
    t.eq(len(t.stand(tpcds_benchmark, inputs = {"scale_factor": 1.0}).runner.all()), 1)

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
