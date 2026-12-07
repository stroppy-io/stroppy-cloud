load("@testing", "t")
load("baseline.star", "baseline_postgres")

def test_the_probe_table_on_a_single_primary():
    st = t.stand(baseline_postgres, inputs = {"replicas": 0, "rows": 10000})
    t.eq(st.db.count, 1)
