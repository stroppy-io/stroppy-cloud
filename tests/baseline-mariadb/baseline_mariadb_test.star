load("@testing", "t")
load("test.star", "baseline_mariadb")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(baseline_mariadb, inputs = {})
    t.eq([st.mariadb.count], [1])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(baseline_mariadb, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["baseline" in str(call), ":3306)" in str(call)], [True, True])
