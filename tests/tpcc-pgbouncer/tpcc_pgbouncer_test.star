load("@testing", "t")
load("test.star", "tpcc_pgbouncer")

def test_the_pooler_has_a_machine_of_its_own():
    st = t.stand(tpcc_pgbouncer, inputs = {})
    t.eq([st.postgres.count, st.pgbouncer.count, len(st.front.all())], [1, 1, 1])

def test_the_pool_follows_the_servers_machine():
    st = t.stand(tpcc_pgbouncer, inputs = {})
    # The fixture's machine has 4 vCPU: the floor of the pool.
    t.eq("default_pool_size = 20\n" in st.pgbouncer.files(st.front.first())["/etc/pgbouncer/pgbouncer.ini"], True)
