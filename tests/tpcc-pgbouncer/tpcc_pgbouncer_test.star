load("@testing", "t")
load("test.star", "tpcc_pgbouncer")

def test_the_pooler_is_the_only_difference():
    for pooled in [False, True]:
        st = t.stand(tpcc_pgbouncer, inputs = {"pooled": pooled})
        t.eq([st.postgres.count, len(st.front.all())], [1, 1 if pooled else 0])

def test_the_pool_follows_the_servers_machine():
    st = t.stand(tpcc_pgbouncer, inputs = {})
    # The fixture's machine has 4 vCPU: the floor of the pool.
    t.eq("default_pool_size = 20\n" in st.pgbouncer.files(st.front.first())["/etc/pgbouncer/pgbouncer.ini"], True)
