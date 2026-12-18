load("@testing", "t")
load("baseline.star", "baseline_picodata", "baseline_postgres")
load("stroppy/std@v0/workload.star", "stroppy_issue")

def test_the_probe_table_on_a_single_primary():
    st = t.stand(baseline_postgres, inputs = {"replicas": 0, "rows": 10000})
    t.eq(st.db.count, 1)

# A script stroppy cannot run on an engine yet is refused before the queue,
# naming the stroppy issue: the probe table has no primary key and Picodata
# requires one (stroppy#309).
def test_picodata_is_refused_until_stroppy_309():
    t.refused(baseline_picodata, t.bind(baseline_picodata, inputs = {}), stroppy_issue)
