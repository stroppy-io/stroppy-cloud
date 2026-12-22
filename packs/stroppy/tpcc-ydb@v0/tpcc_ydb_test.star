load("@testing", "t")
load("tpcc_ydb.star", "tpcc_ydb")

def test_erasure_coding_brings_eight_storage_nodes():
    for erasure, count in {"none": 1, "block-4-2": 8}.items():
        st = t.stand(tpcc_ydb, inputs = {"erasure": erasure})
        t.eq([st.ydb_storage.count, st.ydb.count], [count, 1])

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_ydb, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("ydb" in first["args"], True)
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)
