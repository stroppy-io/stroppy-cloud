load("@testing", "t")
load("iceberg.star", "tpcds", "simple_s3", "report_missing", "report_incomplete", "query_data")

IMAGE = "stroppy-iceberg-local:v6.6.0"


def test_tpcds_stand():
    st = t.stand(tpcds, inputs = {"image": IMAGE})
    t.eq(st.warehouse.count, 1)
    t.eq(st.create_bucket.count, 1)
    t.eq(st.catalog.count, 1)
    t.eq(st.trino.count, 1)
    t.eq(st.runner.count, 1)


def test_simple_stand_needs_no_query_engine():
    st = t.stand(simple_s3, inputs = {"image": IMAGE})
    t.eq(st.warehouse.count, 1)
    t.eq(st.catalog.count, 1)
    t.eq(len(st.machines), 2)
    t.eq([s.key for s in simple_s3.steps], ["load_and_verify"])


def test_missing_load_report_is_a_typed_failure():
    t.failed(tpcds, t.fake_ctx(inputs = {"image": IMAGE}), report_missing)


def test_missing_load_contribution_is_a_typed_failure():
    ctx = t.fake_ctx(inputs = {"image": IMAGE}, files = {"/ws/out/load.json": "{}"})
    t.failed(tpcds, ctx, report_incomplete)


def test_query_report_keeps_the_scope_of_each_value():
    data = query_data({"workload_reports": [{
        "kind": "tpcds.query_benchmark",
        "schema": 1,
        "status": "ok",
        "data": {
            "engine": "trino",
            "queries": [{"name": "query_1", "median_ms": 12.5, "p95_ms": 15.0, "max_ms": 19.0}],
            "phases": [
                {"name": "power", "complete": True, "seconds": 2.0, "statements_per_second": 51.5},
                {"name": "throughput", "complete": True, "seconds": 3.0, "statements_per_second": 70.0},
            ],
        },
    }]})
    t.eq(data["queries"][0]["p95_ms"], 15.0)
    t.eq([p["name"] for p in data["phases"]], ["power", "throughput"])
    t.eq([p["statements_per_second"] for p in data["phases"]], [51.5, 70.0])


def test_rejects_partial_query_results():
    data = query_data({"workload_reports": [{
        "kind": "tpcds.query_benchmark",
        "schema": 1,
        "status": "ok",
        "data": {
            "engine": "trino",
            "queries": [{"name": "query_1", "p95_ms": 15.0}],
            "phases": [{"name": "power", "complete": False}],
        },
    }]})
    t.eq(data, None)
