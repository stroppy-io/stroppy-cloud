load("@testing", "t")
load("test.star", "tpch_orioledb_pgbouncer")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_orioledb_pgbouncer, inputs = {})
    t.eq([st.orioledb.count, st.pgbouncer.count], [1, 1])

def test_the_load_goes_to_the_pooler():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_orioledb_pgbouncer, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", ":6432/" in str(call)], [True, True])

def test_the_server_takes_the_whole_pool():
    st = t.stand(tpch_orioledb_pgbouncer, machines = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 1302}}})
    number = lambda text, name: int(text.partition(name + " = ")[2].partition("\n")[0])
    lent = number(st.pgbouncer.files(st.pooler.first())["/etc/pgbouncer/pgbouncer.ini"], "max_db_connections")
    t.eq(number(st.orioledb.files(st.db.first())["/etc/stroppy/postgresql.conf"], "max_connections") > lent, True)

def test_every_beta_has_its_image():
    for version in ["beta17-pg16", "beta18-pg18", "beta19-pg17"]:
        st = t.stand(tpch_orioledb_pgbouncer, inputs = {"version": version})
        t.eq(st.orioledb.image, "orioledb/orioledb:" + version)
