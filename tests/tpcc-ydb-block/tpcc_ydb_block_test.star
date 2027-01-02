load("@testing", "t")
load("test.star", "tpcc_ydb_block")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcc_ydb_block, inputs = {})
    t.eq([st.ydb_storage.count, st.ydb.count], [10, 3])

def test_the_disks_take_a_queue():
    # An SSD gets four requests at a time from YDB, whatever the disk can do.
    st = t.stand(tpcc_ydb_block, inputs = {})
    conf = st.ydb_storage.files(st.storage.first())["/opt/ydb/cfg/config.yaml"]
    t.eq([conf.count("type: NVME"), "SSD" in conf], [2, False])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_ydb_block, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcc/tx" in str(call), ":2136/" in str(call)], [True, True])
