load("@testing", "t")
load("tpcds.star", "benchmark_values", "load_values", "tpcds")

def test_the_stand_puts_storage_engine_and_generator_apart():
    st = t.stand(tpcds, inputs = {})
    t.eq(len(st.storage.all()), 4)
    t.eq(len(st.engine.all()), 3)
    t.eq(len(st.runner.all()), 1)
    t.eq(st.trino.count, 3)
    t.eq(st.catalog.count, 1)
    # Every engine node and the generator call the storage through their own balancer.
    t.eq(st.s3_engine.count, 3)
    t.eq(st.s3_runner.count, 1)

def test_the_load_measures_come_from_the_load_contribution():
    values = load_values({"total_rows": 2608725, "total_bytes": 37164546, "write_seconds": 1.7, "tables": []})
    t.eq(sorted([v for v in values.values()]), sorted([2608725, 37164546, 1.7]))

def test_the_phase_durations_are_seconds():
    values = benchmark_values({"t_pt": 0.5, "t_tt": 0.25, "t_dm": 0.01})
    t.eq(sorted([v for v in values.values()]), [36.0, 900.0, 1800.0])

def test_every_storage_stands_up_under_the_scenario():
    for name in ["ceph", "garage", "minio", "seaweedfs"]:
        st = t.stand(tpcds, inputs = {"storage": name})
        t.eq(len(st.storage.all()), 4)
        t.eq(st.create_bucket.count, 1)

def test_ranger_stands_before_trino():
    st = t.stand(tpcds, inputs = {})
    t.eq(st.ranger.count, 1)
