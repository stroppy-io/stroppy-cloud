load("@testing", "t")
load("test.star", "tpcc_mariadb_semisync_maxscale")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_mariadb_semisync_maxscale, inputs = {})
    t.eq([st.mariadb.count, st.mariadb_replica.count, st.maxscale.count], [1, 2, 1])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_mariadb_semisync_maxscale, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), ":4006)" in str(call)], [True, True])

def test_the_measurement_waits_for_the_replicas():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_mariadb_semisync_maxscale, ctx)
    fill, wait, work = [str(call) for call in t.calls(ctx, "container")]
    t.eq(["MASTER_GTID_WAIT('$held'" in one for one in [fill, wait, work]], [False, True, False])
