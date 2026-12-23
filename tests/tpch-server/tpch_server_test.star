load("@testing", "t")
load("test.star", "tpch_server")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 2, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 99}},
    {"number": 2, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}},
]}}]})
PASS = json.encode({"workload_reports": [], "metrics": {"tpch_q1_duration": {"count": 1, "average": 1500}, "tpch_q2_duration": {"count": 1, "average": 500}}})

def test_a_full_run_takes_the_streams_of_its_scale():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_server, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq(args[args.index("--streams") + 1], "3")

def test_a_query_has_a_limit():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10, "query_timeout": "30m"})
    t.run(tpch_server, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq(args[args.index("--query-timeout") + 1], "30m0s")

def test_a_pass_is_the_queries_once():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": PASS}, inputs = {"mode": "pass", "database": "ydb"})
    t.run(tpch_server, ctx)
    t.eq("--iterations" in t.calls(ctx, "container")[0]["args"], True)

def _conf(database, scale, cpu, ram_gb, disk_gb):
    st = t.stand(tpch_server, inputs = {"database": database, "scale_factor": scale},
                 machines = {"db": {"vcpu": cpu, "ram_gb": ram_gb, "disks": {"data": disk_gb}}})
    service = {"postgres-18": "postgres"}.get(database, database)
    return "\n".join([text for path, text in getattr(st, service).files(st.db.first()).items() if path.endswith("postgresql.conf") or path.endswith("stroppy.cnf")])

def test_a_database_is_tuned_for_the_queries_that_run_at_once():
    for database, small, large in [
        ("postgres-18", ["work_mem = 120MB", "max_parallel_workers_per_gather = 4", "io_workers = 3"], ["work_mem = 184MB", "max_parallel_workers_per_gather = 16", "io_workers = 8"]),
        ("orioledb", ["work_mem = 104MB"], ["work_mem = 168MB"]),
        ("mysql", ["join_buffer_size = 128M", "innodb_io_capacity_max = 2500"], ["join_buffer_size = 640M", "innodb_io_capacity_max = 30000"]),
        ("mariadb", ["join_cache_level = 8", "tmp_table_size = 128M"], ["join_buffer_space_limit = 2684354560", "tmp_table_size = 1024M"]),
    ]:
        for wanted, text in [(small, _conf(database, 10, 4, 16, 93)), (large, _conf(database, 100, 32, 128, 1302))]:
            for line in wanted:
                t.eq([database, line, line + "\n" in text + "\n"], [database, line, True])
