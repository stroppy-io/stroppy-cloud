load("@testing", "t")
load("noop.star", "noop", "sql_text", "tpcc")

def test_the_runner_is_the_whole_stand():
    st = t.stand(tpcc, inputs = {"warehouses": 4})
    t.eq(len(st.runner.all()), 1)
    t.eq(noop.driver, "noop")
    t.eq(noop.url(st, struct()), "noop://localhost")

def test_sql_body_without_a_section_runs_inline():
    t.eq(sql_text("SELECT 1"), "--= inline\nSELECT 1")
    t.eq(sql_text("--= smoke\nSELECT 1;"), "--= smoke\nSELECT 1;")
