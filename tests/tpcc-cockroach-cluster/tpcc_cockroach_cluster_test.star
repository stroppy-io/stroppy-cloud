load("@testing", "t")
load("test.star", "tpcc_cockroach_cluster")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_cockroach_cluster, inputs = {})
    t.eq([st.cockroach.count, st.haproxy.count, st.balancer.count], [3, 2, 1])
    # A wider offset leaves a CREATE INDEX no room ahead of a node's clock.
    t.eq("--max-offset=500ms" in st.cockroach.cmd(st.cockroach.first().machine), True)

def test_repeatable_read_only_where_the_server_knows_it():
    for version, known in [("24.1", False), ("24.3", True), ("26.3", True)]:
        st = t.stand(tpcc_cockroach_cluster, inputs = {"version": version})
        t.eq([version, "repeatable_read_isolation" in str(st.cockroach_init.files)], [version, known])

def test_the_load_goes_to_the_proxy():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcc_cockroach_cluster, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/procs" in str(call), "127.0.0.1:26257/" in str(call)], [True, True])
