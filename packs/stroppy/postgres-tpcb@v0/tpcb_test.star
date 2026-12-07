load("@testing", "t")
load("tpcb.star", "tpcb", "tpcb_procs_orioledb")

def test_one_branch_on_a_single_primary():
    st = t.stand(tpcb, inputs = {"branches": 1, "replicas": 0})
    t.eq(st.db.count, 1)
    t.eq(len(st.runner.all()), 1)

def test_procedures_on_orioledb():
    st = t.stand(tpcb_procs_orioledb, inputs = {"branches": 4})
    t.eq(st.db.count, 1)
