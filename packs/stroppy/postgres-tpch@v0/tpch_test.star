load("@testing", "t")
load("tpch.star", "tpch_full", "tpch_power", "min_streams", "streams_too_few")

def test_the_tpc_h_minimum_streams():
    t.eq(min_streams(1.0), 2)
    t.eq(min_streams(100.0), 5)
    t.eq(min_streams(0.01), 2)

def test_power_needs_one_worker_and_full_the_stream_sessions():
    t.eq(len(t.stand(tpch_power, inputs = {"scale_factor": 1.0}).runner.all()), 1)
    t.eq(len(t.stand(tpch_full, inputs = {"scale_factor": 1.0}).runner.all()), 1)

def test_refuses_too_few_streams_for_the_scale_factor():
    st = t.bind(tpch_full, inputs = {"scale_factor": 10.0, "streams": 2})
    t.refused(tpch_full, st, streams_too_few)
