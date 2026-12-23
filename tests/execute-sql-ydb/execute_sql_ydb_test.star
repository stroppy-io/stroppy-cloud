load("@testing", "t")
load("test.star", "execute_sql_ydb")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(execute_sql_ydb, inputs = {})
    t.eq([st.ydb_storage.count, st.ydb.count], [1, 1])

def test_the_load_goes_to_the_database():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(execute_sql_ydb, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["execute_sql" in str(call), ":2136/" in str(call)], [True, True])
