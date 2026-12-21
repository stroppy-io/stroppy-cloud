# The external database of the old catalog: nothing is deployed for it, the
# runner measures it through its protocol's exporter, with the same DSN the
# workload connects with. The DSN is a secret input: masked in forms and logs.
load("@stand", "service")
load("@test", "input")
load("stroppy/std@v0/workload.star", "benchmark", "load_duration", "tps", "inject_inputs", "inject_parameters", "sql_sections")

# A DSN speaks one protocol, so the driver is fixed with the test: one test
# per protocol. Each protocol takes the scripts the old catalog gave it; a
# workload refuses the others.
protocols = ["pg", "mysql", "picodata", "ydb_grpc", "ydb_grpcs", "cockroach"]
drivers = {"pg": "pg", "mysql": "mysql", "picodata": "picodata",
           "ydb_grpc": "ydb", "ydb_grpcs": "ydb", "cockroach": "crdb"}
# The catalog's matrix of protocol and script: procedures only where the
# server has them, TPC-DS everywhere but CockroachDB (no ROLLUP), banking
# the same, and its fault injection on PostgreSQL only: it needs Macavity.
scripts = {
    "pg": ["tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking", "banking/inject"],
    "mysql": ["tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
    "picodata": ["tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
    "ydb_grpc": ["tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
    "ydb_grpcs": ["tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
    "cockroach": ["tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "simple", "execute_sql", "baseline"],
}

# The exporters the old compiler placed on the runner, with every collector
# of the pinned images turned on.
postgres_exporter_image = "quay.io/prometheuscommunity/postgres-exporter:v0.18.1"
mysqld_exporter_image = "prom/mysqld-exporter:v0.19.0"
postgres_exporter_port = 9187
mysqld_exporter_port = 9104
postgres_collectors = ["database_wraparound", "long_running_transactions", "postmaster", "process_idle", "stat_activity_autovacuum", "stat_checkpointer", "stat_statements", "stat_wal_receiver", "statio_user_indexes"]
mysqld_collectors = ["auto_increment.columns", "binlog_size", "engine_innodb_status", "global_status", "global_variables", "slave_status", "slave_hosts", "info_schema.clientstats", "info_schema.innodb_cmp", "info_schema.innodb_cmpmem", "info_schema.innodb_metrics", "info_schema.innodb_tablespaces", "info_schema.processlist", "info_schema.query_response_time", "info_schema.replica_host", "info_schema.schemastats", "info_schema.tables", "info_schema.tablestats", "info_schema.userstats", "mysql.user", "sys.user_summary", "perf_schema.eventsstatements", "perf_schema.eventsstatementssum", "perf_schema.eventswaits", "perf_schema.file_events", "perf_schema.file_instances", "perf_schema.indexiowaits", "perf_schema.memory_events", "perf_schema.replication_applier_status_by_worker", "perf_schema.tableiowaits", "perf_schema.tablelocks"]

def postgres_exporter_cmd():
    return ["--web.listen-address=:%d" % postgres_exporter_port] + ["--collector." + c for c in postgres_collectors]

def mysqld_exporter_cmd(address, user):
    return ["--mysqld.address=" + address, "--mysqld.username=" + user,
            "--web.listen-address=:%d" % mysqld_exporter_port] + ["--collect." + c for c in mysqld_collectors]

# The go-sql-driver form stroppy takes: user[:password]@tcp(host:port)/db.
def mysql_dsn_parts(dsn):
    login, at, tail = dsn.partition("@tcp(")
    if not at:
        return None
    user, colon, password = login.partition(":")
    return struct(user = user, password = password, address = tail.partition(")")[0])

# -- Inputs --
dsn = input.string("dsn", min_len = 3, max_len = 4096, secret = True,
                   default = "postgres://stroppy@db.example.internal:5432/stroppy")
sql_body = input.text("sql_body", default = "SELECT 1")
# The statement run once before any run, through the workload's driver: the
# DSN works and the database answers.
probe_query = input.string("probe_query", min_len = 1, max_len = 1024, default = "SELECT 1")
# The database is not ours: the workload drops its tables only when asked.
truncate_before_run = input.bool("truncate_before_run", default = False)

def stand(i, env, workload):
    """The runner is the workload's; PostgreSQL and MySQL get their exporter on it."""
    if i.protocol == "pg":
        return [service("exporter", on = workload.runner, image = postgres_exporter_image,
                        ports = [postgres_exporter_port], env = {"DATA_SOURCE_NAME": i.dsn},
                        cmd = postgres_exporter_cmd(), scrape = ":%d/metrics" % postgres_exporter_port,
                        restart = "always")]
    if i.protocol == "mysql":
        parts = mysql_dsn_parts(i.dsn)
        if parts == None:
            return []
        return [service("exporter", on = workload.runner, image = mysqld_exporter_image,
                        ports = [mysqld_exporter_port], env = {"MYSQLD_EXPORTER_PASSWORD": parts.password},
                        cmd = mysqld_exporter_cmd(parts.address, parts.user),
                        scrape = ":%d/metrics" % mysqld_exporter_port, restart = "always")]
    return []

def client(items, i):
    return None

def url(st, i):
    return i.dsn

def engine(proto):
    protocol = input.choice("protocol", [proto], default = proto, facet = "system")
    return struct(inputs = [protocol, dsn, probe_query, truncate_before_run], scripts = scripts[proto], driver = drivers[proto],
                  stand = stand, client = client, url = url,
                  probe_sql = lambda i: i.probe_query,
                  kept_steps = lambda i: [] if i.truncate_before_run else ["drop_schema"],
                  # The run table's name of the stand: a CEL expression over the run's inputs.
                  subject = "'external · ' + inputs.protocol")

def sql_params(script, extra):
    if script == "execute_sql":
        return lambda i: {"sql-body": sql_sections(i.sql_body)}
    return lambda i: extra

pg = engine("pg")
mysql = engine("mysql")
picodata = engine("picodata")
ydb_grpc = engine("ydb_grpc")
ydb_grpcs = engine("ydb_grpcs")
cockroach = engine("cockroach")

# -- The export: one test per script and protocol --
tpcc_pg = benchmark("tpcc_pg", pg, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx", {}), measure_from = "workload")

tpcb_pg = benchmark("tpcb_pg", pg, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx", {}), measure_from = "workload")

tpch_pg = benchmark("tpch_pg", pg, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx", {}), measure_from = "workload")

simple_pg = benchmark("simple_pg", pg, "simple", [], lambda i: 0, sql_params("simple", {}), measure_from = "workload")

execute_sql_pg = benchmark("execute_sql_pg", pg, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql", {}), measure_from = "workload")

baseline_pg = benchmark("baseline_pg", pg, "baseline", [], lambda i: 0, sql_params("baseline", {}), measure_from = "workload")

tpcc_mysql = benchmark("tpcc_mysql", mysql, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx", {}), measure_from = "workload")

tpcb_mysql = benchmark("tpcb_mysql", mysql, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx", {}), measure_from = "workload")

tpch_mysql = benchmark("tpch_mysql", mysql, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx", {}), measure_from = "workload")

simple_mysql = benchmark("simple_mysql", mysql, "simple", [], lambda i: 0, sql_params("simple", {}), measure_from = "workload")

execute_sql_mysql = benchmark("execute_sql_mysql", mysql, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql", {}), measure_from = "workload")

baseline_mysql = benchmark("baseline_mysql", mysql, "baseline", [], lambda i: 0, sql_params("baseline", {}), measure_from = "workload")

tpcc_picodata = benchmark("tpcc_picodata", picodata, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx", {}), measure_from = "workload")

tpcb_picodata = benchmark("tpcb_picodata", picodata, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx", {}), measure_from = "workload")

tpch_picodata = benchmark("tpch_picodata", picodata, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx", {}), measure_from = "workload")

simple_picodata = benchmark("simple_picodata", picodata, "simple", [], lambda i: 0, sql_params("simple", {}), measure_from = "workload")

execute_sql_picodata = benchmark("execute_sql_picodata", picodata, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql", {}), measure_from = "workload")

baseline_picodata = benchmark("baseline_picodata", picodata, "baseline", [], lambda i: 0, sql_params("baseline", {}), measure_from = "workload")

tpcc_ydb_grpc = benchmark("tpcc_ydb_grpc", ydb_grpc, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx", {}), measure_from = "workload")

tpcb_ydb_grpc = benchmark("tpcb_ydb_grpc", ydb_grpc, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx", {}), measure_from = "workload")

tpch_ydb_grpc = benchmark("tpch_ydb_grpc", ydb_grpc, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx", {}), measure_from = "workload")

simple_ydb_grpc = benchmark("simple_ydb_grpc", ydb_grpc, "simple", [], lambda i: 0, sql_params("simple", {}), measure_from = "workload")

execute_sql_ydb_grpc = benchmark("execute_sql_ydb_grpc", ydb_grpc, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql", {}), measure_from = "workload")

baseline_ydb_grpc = benchmark("baseline_ydb_grpc", ydb_grpc, "baseline", [], lambda i: 0, sql_params("baseline", {}), measure_from = "workload")

tpcc_ydb_grpcs = benchmark("tpcc_ydb_grpcs", ydb_grpcs, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx", {}), measure_from = "workload")

tpcb_ydb_grpcs = benchmark("tpcb_ydb_grpcs", ydb_grpcs, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx", {}), measure_from = "workload")

tpch_ydb_grpcs = benchmark("tpch_ydb_grpcs", ydb_grpcs, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx", {}), measure_from = "workload")

simple_ydb_grpcs = benchmark("simple_ydb_grpcs", ydb_grpcs, "simple", [], lambda i: 0, sql_params("simple", {}), measure_from = "workload")

execute_sql_ydb_grpcs = benchmark("execute_sql_ydb_grpcs", ydb_grpcs, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql", {}), measure_from = "workload")

baseline_ydb_grpcs = benchmark("baseline_ydb_grpcs", ydb_grpcs, "baseline", [], lambda i: 0, sql_params("baseline", {}), measure_from = "workload")

tpcc_cockroach = benchmark("tpcc_cockroach", cockroach, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx", {}), measure_from = "workload")

tpcb_cockroach = benchmark("tpcb_cockroach", cockroach, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx", {}), measure_from = "workload")

tpch_cockroach = benchmark("tpch_cockroach", cockroach, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx", {}), measure_from = "workload")

simple_cockroach = benchmark("simple_cockroach", cockroach, "simple", [], lambda i: 0, sql_params("simple", {}), measure_from = "workload")

execute_sql_cockroach = benchmark("execute_sql_cockroach", cockroach, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql", {}), measure_from = "workload")

baseline_cockroach = benchmark("baseline_cockroach", cockroach, "baseline", [], lambda i: 0, sql_params("baseline", {}), measure_from = "workload")

# -- The rest of the catalog's matrix, by protocol --

tpcds_pg = benchmark("tpcds_pg", pg, "tpcds", [], lambda i: 0, sql_params("tpcds", {}), measure_from = "workload")
# One invocation, as the old run against an external database: nothing is loaded apart.
banking_pg = benchmark("banking_pg", pg, "banking", [], lambda i: 0, sql_params("banking", {}), headline = tps, measure_from = "transfer")
banking_inject_pg = benchmark("banking_inject_pg", pg, "banking/inject", inject_inputs, lambda i: 0, lambda i: inject_parameters(i), headline = tps, measure_from = "transfer")
tpcc_procs_pg = benchmark("tpcc_procs_pg", pg, "tpcc/procs", [], lambda i: 0, sql_params("tpcc/procs", {}), measure_from = "workload")
tpcb_procs_pg = benchmark("tpcb_procs_pg", pg, "tpcb/procs", [], lambda i: 0, sql_params("tpcb/procs", {}), measure_from = "workload")

tpcds_mysql = benchmark("tpcds_mysql", mysql, "tpcds", [], lambda i: 0, sql_params("tpcds", {}), measure_from = "workload")
banking_mysql = benchmark("banking_mysql", mysql, "banking", [], lambda i: 0, sql_params("banking", {}), headline = tps, measure_from = "transfer")
tpcc_procs_mysql = benchmark("tpcc_procs_mysql", mysql, "tpcc/procs", [], lambda i: 0, sql_params("tpcc/procs", {}), measure_from = "workload")
tpcb_procs_mysql = benchmark("tpcb_procs_mysql", mysql, "tpcb/procs", [], lambda i: 0, sql_params("tpcb/procs", {}), measure_from = "workload")

# Picodata loads TPC-DS and runs no query, as the old catalog limited it.
tpcds_picodata = benchmark("tpcds_picodata", picodata, "tpcds", [], lambda i: 0,
                           sql_params("tpcds", {"no-steps": "validate_answers,workload"}), headline = load_duration)
banking_picodata = benchmark("banking_picodata", picodata, "banking", [], lambda i: 0, sql_params("banking", {}), headline = tps, measure_from = "transfer")

tpcds_ydb_grpc = benchmark("tpcds_ydb_grpc", ydb_grpc, "tpcds", [], lambda i: 0, sql_params("tpcds", {}), measure_from = "workload")
banking_ydb_grpc = benchmark("banking_ydb_grpc", ydb_grpc, "banking", [], lambda i: 0, sql_params("banking", {}), headline = tps, measure_from = "transfer")

tpcds_ydb_grpcs = benchmark("tpcds_ydb_grpcs", ydb_grpcs, "tpcds", [], lambda i: 0, sql_params("tpcds", {}), measure_from = "workload")
banking_ydb_grpcs = benchmark("banking_ydb_grpcs", ydb_grpcs, "banking", [], lambda i: 0, sql_params("banking", {}), headline = tps, measure_from = "transfer")

tpcc_procs_cockroach = benchmark("tpcc_procs_cockroach", cockroach, "tpcc/procs", [], lambda i: 0, sql_params("tpcc/procs", {}), measure_from = "workload")
tpcb_procs_cockroach = benchmark("tpcb_procs_cockroach", cockroach, "tpcb/procs", [], lambda i: 0, sql_params("tpcb/procs", {}), measure_from = "workload")
