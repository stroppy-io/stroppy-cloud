load("@testing", "t")
load("test.star", "tpcb_mysql_group")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_mysql_group, inputs = {})
    t.eq([st.mysql.count, st.mysql_replica.count], [1, 2])

def test_the_load_goes_to_the_server():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_mysql_group, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), ":3306)" in str(call)], [True, True])

def test_a_machine_outside_the_group_is_answered_not_refused():
    st = t.stand(tpcb_mysql_group, inputs = {})
    conf = [text for text in st.mysql.files(st.db.first()).values() if "ip_allowlist" in text][0]
    allowed = conf.partition("ip_allowlist = ")[2].partition("\n")[0]
    t.eq([net in allowed for net in ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"]], [True, True, True])
