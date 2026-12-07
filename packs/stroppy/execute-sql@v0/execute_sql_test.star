load("@testing", "t")
load("execute_sql.star", "execute_sql_postgres", "no_section")

def test_a_body_without_a_section_is_refused():
    st = t.bind(execute_sql_postgres, inputs = {"sql_body": "SELECT 1"})
    t.refused(execute_sql_postgres, st, no_section)
