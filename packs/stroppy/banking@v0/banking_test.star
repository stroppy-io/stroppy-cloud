load("@testing", "t")
load("stroppy/picodata@v0/picodata.star", "script_needs_26")
load("banking.star", "banking_orioledb", "banking_picodata", "banking_postgres", "banking_ydb")
load("stroppy/std@v0/workload.star", "stroppy_issue")

def test_the_accounts_on_a_single_primary():
    st = t.stand(banking_postgres, inputs = {"replicas": 0, "accounts": 100})
    t.eq(st.db.count, 1)

# Picodata 25.3 cannot run it with stroppy 6.7.1; 26.1 can.
def test_picodata_25_3_is_refused():
    t.refused(banking_picodata, t.bind(banking_picodata, inputs = {"version": "25.3"}), script_needs_26)

# Banking on YDB fails create_schema (stroppy#311), on OrioleDB its transfer
# (stroppy#312): both are refused before the queue until stroppy fixes them.
def test_open_stroppy_issues_are_refused():
    t.refused(banking_ydb, t.bind(banking_ydb, inputs = {}), stroppy_issue)
    t.refused(banking_orioledb, t.bind(banking_orioledb, inputs = {}), stroppy_issue)
