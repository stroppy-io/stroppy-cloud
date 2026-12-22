load("@testing", "t")
load("tpcds_trino_s3r.star", "tpcds_trino_s3r")

def test_the_stand_is_what_the_test_says():
    st = t.stand(tpcds_trino_s3r, inputs = {})
    t.eq([len(r.all()) for r in [st.storage, st.engine, st.runner]], [4, 3, 1])
    t.eq([st.s3r.count, st.trino.count, st.s3_engine.count, st.s3_runner.count], [4, 3, 3, 1])
    t.eq([st.catalog.count, st.postgres.count, st.postgres_exporter.count, st.ranger.count], [1, 1, 1, 1])

def test_ranger_checks_the_queries():
    st = t.stand(tpcds_trino_s3r, inputs = {})
    files = st.trino.files(st.engine.all()[2])
    t.eq("access-control.name=ranger" in files["/etc/trino/access-control.properties"], True)

REPORT = json.encode({"workload_reports": [
    {"kind": "tpcds.s3_load", "status": "ok", "data": {"write_seconds": 1.7, "total_bytes": 37164546}},
    {"kind": "tpcds.benchmark", "status": "ok", "data": {"t_pt": 0.5, "t_tt": 0.2, "t_dm": 0.1}}]})

def test_it_loads_then_runs_the_sequence():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_trino_s3r, ctx)
    first, second = t.calls(ctx, "container")
    t.eq([first["args"][1], second["args"][1]], ["tpcds/s3", "tpcds"])
