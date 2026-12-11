load("@testing", "t")
load("pg_noop.star", "tpcc", "tpcds", "old_build", "url", "pg_noop")

def test_one_server_without_a_disk():
    st = t.stand(tpcc, inputs = {"port": 6432, "workers": 4})
    t.eq(st.db.count, 1)
    t.eq(st.pg_noop.count, 1)
    t.eq(url(st, struct(port = 6432)), "postgresql://postgres@%s:6432/postgres?sslmode=disable" % st.pg_noop.first().ip)

def test_build_0_1_2_cannot_answer_tpc_c():
    st = t.bind(tpcc, inputs = {"version": "0.1.2"})
    t.refused(tpcc, st, old_build)

def test_tpcds_runs_on_both_builds():
    st = t.stand(tpcds, inputs = {"version": "0.1.2"})
    t.eq(st.pg_noop.count, 1)

def test_the_old_build_takes_the_gp_dialect():
    # It answers stroppy's family probe as a Greenplum-family server does.
    t.eq(pg_noop.dialects(struct(version = "0.1.2")), {"tpch/tx": "gp", "tpcds": "gp"})
    t.eq(pg_noop.dialects(struct(version = "0.2.0")), {})
