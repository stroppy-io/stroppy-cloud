load("@testing", "t")
load("banking.star", "banking_postgres")

def test_the_accounts_on_a_single_primary():
    st = t.stand(banking_postgres, inputs = {"replicas": 0, "accounts": 100})
    t.eq(st.db.count, 1)
