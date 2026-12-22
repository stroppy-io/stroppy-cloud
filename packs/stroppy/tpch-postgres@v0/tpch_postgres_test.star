load("@testing", "t")
load("tpch_postgres.star", "tpch_postgres")
load("stroppy/std@v1/tpch.star", "power_seconds", "qphh")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 2, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 99}},
    {"number": 2, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}},
]}}]})

def test_it_records_the_run_the_report_selected():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_postgres, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq(args[args.index("--streams") + 1], "3")
    t.eq("--sql-dialect" in args, False)
