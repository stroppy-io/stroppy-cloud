load("@testing", "t")
load("pgbench.star", "number", "pgbench")

# What pgbench prints.
SAID = """transaction type: <builtin: TPC-B (sort of)>
scaling factor: 100
latency average = 2.114 ms
initial connection time = 41.003 ms
tps = 15134.812345 (without initial connection time)
"""

def test_the_stand_is_a_server_and_a_client():
    st = t.stand(pgbench, inputs = {})
    t.eq([st.postgres.count, st.postgres_exporter.count, len(st.runner.all())], [1, 1, 1])

def test_the_numbers_come_from_the_output():
    t.eq(number(SAID, "tps = "), 15134.812345)
    t.eq(number(SAID, "latency average = "), 2.114)
