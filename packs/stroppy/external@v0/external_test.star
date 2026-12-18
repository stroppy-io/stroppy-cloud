load("@testing", "t")
load("external.star", "url", "simple_pg", "simple_ydb_grpc", "mysql_dsn_parts", "tpcc_pg", "tpch_pg")
load("stroppy/std@v0/workload.star", "probe_failed")

# Invented logins of a host that does not exist: the old compiler's own examples.
PG_DSN = "postgres://test:example@db.internal:5432/bench"
MYSQL_DSN = "test:example@tcp(db.internal:3306)/bench"

# The exporter is declared by the PostgreSQL and MySQL tests only; the
# publication check reads one stand per test, so the field is read by name.
def test_postgres_exporter_on_the_runner():
    st = t.stand(simple_pg, inputs = {"dsn": PG_DSN})
    t.eq(len(st.runner.all()), 1)
    t.eq(getattr(st, "exporter", None).count, 1)
    t.eq(url(st, struct(dsn = PG_DSN)), PG_DSN)

def test_protocols_without_an_exporter_deploy_nothing():
    st = t.stand(simple_ydb_grpc, inputs = {"dsn": "grpc://db.internal:2136/Root/bench"})
    t.eq(len(st.runner.all()), 1)
    t.eq(getattr(st, "exporter", None), None)

def test_mysql_dsn_parts():
    parts = mysql_dsn_parts(MYSQL_DSN)
    t.eq(parts.user, "test")
    t.eq(parts.address, "db.internal:3306")
    t.eq(mysql_dsn_parts("postgres://no-tcp-form"), None)

# A test on a brought database sizes the script the same as a stand of the
# catalog: the warehouses reach stroppy as its scale factor.
def test_the_scale_of_a_brought_database():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"dsn": PG_DSN, "warehouses": 5, "load_workers": 4})
    t.run(tpcc_pg, ctx)
    args = t.calls(ctx, "container")[1]["args"]   # after the probe
    t.eq("--scale-factor=5" in args, True)
    t.eq("--load-workers=4" in args, True)

# The probe query runs once before the runs through the same driver; the
# brought database keeps its tables unless the launch lets the workload
# drop them.
def test_probe_and_kept_tables():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"dsn": PG_DSN, "probe_query": "SELECT 42"})
    t.run(tpcc_pg, ctx)
    probe, run = t.calls(ctx, "container")
    t.eq(probe["args"][1], "execute_sql")
    t.eq("--sql-body=--= inline\nSELECT 42" in probe["args"], True)
    t.eq(run["args"][run["args"].index("--no-steps") + 1], "drop_schema")
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"dsn": PG_DSN, "truncate_before_run": True})
    t.run(tpcc_pg, ctx)
    t.eq("--no-steps" in t.calls(ctx, "container")[1]["args"], False)

# stroppy exits 0 when the probe's query fails; the report's status refuses it.
def test_a_failed_probe_fails_the_run():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "execute_sql", "status": "completed_with_errors",
                          "metrics": {}, "errors": {"failed_queries": 1}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"dsn": PG_DSN})
    t.failed(tpcc_pg, ctx, probe_failed)

# A selector of the generated query streams is passed whenever it is set,
# even when it equals stroppy's own default: stroppy cannot tell "set to 1"
# from "unset", and the two run different queries. Anything else equal to
# stroppy's default passes no flag.
def test_a_stream_selector_is_passed_whenever_it_is_set():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpch/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    inputs = {"dsn": PG_DSN, "streams": 1, "query_stream": 0, "query_seed": 19620718, "load_workers": 0,
              "runs": [{"name": "main", "executor": "shared-iterations", "vus": 1, "iterations": 1}]}
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = inputs)
    t.run(tpch_pg, ctx)
    args = t.calls(ctx, "container")[1]["args"]
    for flag in ["--streams=1", "--query-stream=0", "--query-seed=19620718"]:
        t.eq(flag in args, True)
    t.eq([a for a in args if a.startswith("--load-workers")], [])

# The load before the measurement is a step of its own on an external
# database too: the measurement opens at stroppy's workload step.
def test_the_measurement_starts_after_the_load():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"dsn": PG_DSN})
    t.eq([w["step"] for w in t.run(tpcc_pg, ctx)], ["probe", "load", "measure"])
