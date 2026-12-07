load("@testing", "t")
load("simple.star", "simple_postgres")

def test_one_primary_and_a_runner():
    st = t.stand(simple_postgres, inputs = {"replicas": 0})
    t.eq(st.db.count, 1)
    t.eq(len(st.runner.all()), 1)
