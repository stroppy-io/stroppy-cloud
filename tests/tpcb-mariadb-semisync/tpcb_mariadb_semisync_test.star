load("@testing", "t")
load("test.star", "tpcb_mariadb_semisync")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_mariadb_semisync, inputs = {})
    t.eq([st.mariadb.count, st.mariadb_replica.count], [1, 2])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_mariadb_semisync, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), ":3306)" in str(call)], [True, True])
