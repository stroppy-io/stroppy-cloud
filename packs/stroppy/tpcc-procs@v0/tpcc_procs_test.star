load("@testing", "t")
load("tpcc_procs.star", "tpcc_procs_postgres", "tpcc_procs_cockroach")

def test_one_warehouse_on_postgres():
    st = t.stand(tpcc_procs_postgres, inputs = {"warehouses": 1, "replicas": 0})
    t.eq(st.db.count, 1)
    t.eq(len(st.runner.all()), 1)

def test_cockroach_takes_its_version():
    st = t.stand(tpcc_procs_cockroach, inputs = {"nodes": 3})
    t.eq(st.db.count, 3)
