load("@testing", "t")
load("tpcds.star", "tpcds", "tpcds_benchmark", "benchmark_streams_shape")

def test_the_benchmark_opens_one_session_per_stream():
    t.eq(len(t.stand(tpcds_benchmark, inputs = {"scale_factor": 1.0}).runner.all()), 1)

def test_refuses_an_odd_or_short_benchmark():
    st = t.bind(tpcds_benchmark, inputs = {"streams": 3})
    t.refused(tpcds_benchmark, st, benchmark_streams_shape)
