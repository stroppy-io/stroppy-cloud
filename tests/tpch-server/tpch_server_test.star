load("@testing", "t")
load("test.star", "tpch_server")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 2, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 99}},
    {"number": 2, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}},
]}}]})
PASS = json.encode({"workload_reports": [], "metrics": {"tpch_q1_duration": {"count": 1, "average": 1500}, "tpch_q2_duration": {"count": 1, "average": 500}}})

def test_a_full_run_takes_the_streams_of_its_scale():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_server, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq(args[args.index("--streams") + 1], "3")

def test_a_query_has_a_limit():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10, "query_timeout": "30m"})
    t.run(tpch_server, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq(args[args.index("--query-timeout") + 1], "30m0s")

def test_a_pass_is_the_queries_once():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": PASS}, inputs = {"mode": "pass", "database": "ydb"})
    t.run(tpch_server, ctx)
    t.eq("--iterations" in t.calls(ctx, "container")[0]["args"], True)
