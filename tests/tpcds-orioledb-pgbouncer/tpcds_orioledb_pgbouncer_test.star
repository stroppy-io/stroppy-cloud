load("@testing", "t")
load("test.star", "tpcds_orioledb_pgbouncer")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_orioledb_pgbouncer, inputs = {})
    t.eq([st.orioledb.count, st.pgbouncer.count], [1, 1])

def test_the_load_goes_to_the_pooler():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_orioledb_pgbouncer, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--benchmark=true" in call["args"], ":6432/" in str(call)], [True, True])

def test_the_queries_once():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": json.encode({"metrics": {}, "workload_reports": []})}, inputs = {"whole": False})
    t.run(tpcds_orioledb_pgbouncer, ctx)
    t.eq("--mode" in t.calls(ctx, "container")[-1]["args"], True)

def test_the_server_takes_the_whole_pool():
    st = t.stand(tpcds_orioledb_pgbouncer, machines = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 1302}}})
    number = lambda text, name: int(text.partition(name + " = ")[2].partition("\n")[0])
    lent = number(st.pgbouncer.files(st.pooler.first())["/etc/pgbouncer/pgbouncer.ini"], "max_db_connections")
    t.eq(number(st.orioledb.files(st.db.first())["/etc/stroppy/postgresql.conf"], "max_connections") > lent, True)

def test_every_beta_has_its_image():
    for version in ["beta17-pg16", "beta18-pg18", "beta19-pg17"]:
        st = t.stand(tpcds_orioledb_pgbouncer, inputs = {"version": version})
        t.eq(st.orioledb.image, "orioledb/orioledb:" + version)
