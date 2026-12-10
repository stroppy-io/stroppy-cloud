load("@testing", "t")
load("execute_sql.star", "execute_sql_postgres")

REPORT = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "execute_sql", "status": "completed",
                      "measurement_seconds": 30, "metrics": {}, "errors": {}})

def _args(inputs):
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = inputs)
    t.run(execute_sql_postgres, ctx)
    return t.calls(ctx, "container")[0]["args"]

# A body without a named section runs as one inline section.
def test_a_body_without_a_section_runs_inline():
    t.eq("--sql-body=--= inline\nSELECT 1" in _args({"replicas": 0, "sql_body": "SELECT 1"}), True)

# A SQL file of stroppy's replaces the body: no body goes to stroppy.
def test_a_sql_file_replaces_the_body():
    args = _args({"replicas": 0, "sql_body": "", "sql_file": "tpch/pico"})
    t.eq("--sql-file=tpch/pico" in args, True)
    t.eq([a for a in args if a.startswith("--sql-body")], [])
