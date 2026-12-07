load("@testing", "t")
load("tpcc.star", "tpcc", "disk_too_small", "consistency_failed")

def test_stand_three_nodes():
    st = t.stand(tpcc, inputs = {"replicas": 2})
    t.eq(len(st.db.all()), 3)
    t.golden(st, "testdata/stand-3.json")

def test_refuses_small_disk():
    st = t.bind(tpcc, inputs = {"warehouses": 10000}, db = t.machine(disk_gb = {"data": 100}))
    t.refused(tpcc, st, disk_too_small)

def test_fails_on_consistency():
    ctx = t.fake_ctx(files = {"/out/report.json": "testdata/report-inconsistent.json"})
    t.failed(tpcc, ctx, consistency_failed)
