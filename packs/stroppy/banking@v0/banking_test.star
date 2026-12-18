load("@testing", "t")
load("stroppy/picodata@v0/picodata.star", "script_needs_26")
load("banking.star", "banking_picodata", "banking_postgres")

def test_the_accounts_on_a_single_primary():
    st = t.stand(banking_postgres, inputs = {"replicas": 0, "accounts": 100})
    t.eq(st.db.count, 1)

# Picodata 25.3 cannot run it with stroppy 6.7.1; 26.1 can.
def test_picodata_25_3_is_refused():
    t.refused(banking_picodata, t.bind(banking_picodata, inputs = {"version": "25.3"}), script_needs_26)
