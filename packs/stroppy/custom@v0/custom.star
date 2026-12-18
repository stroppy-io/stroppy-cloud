# The custom image of the old catalog: the tenant's Docker image on the db
# machines, its data on the data disk, its own ready check, reached in a
# protocol stroppy speaks with the login the image was told to create. The
# environment and the command are JSON text: the form has no structured
# inputs.
load("@stand", "disk", "role", "service")
load("@test", "input")
load("stroppy/std@v0/workload.star", "benchmark", "load_duration", "tps", "inject_inputs", "inject_parameters", "sql_sections")
load("stroppy/std@v0/machines.star", "machines")

# An image speaks one protocol to stroppy, so the driver is fixed with the
# test: one test per protocol. Each protocol takes the scripts the old
# catalog gave it.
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

# The exporters the old compiler gave a PostgreSQL or MySQL image, with every
# collector of the pinned images turned on.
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

# -- Inputs: the old form's names --
image        = input.string("image", min_len = 1, max_len = 512, default = "postgres:17")
port         = input.int("port", min = 1, max = 65535, default = 5432)
user         = input.string("user", default = "stroppy")
password     = input.string("password", secret = True, default = "stroppy")
database     = input.string("database", default = "stroppy")
url_override = input.string("url", default = "")
nodes        = input.int("nodes", min = 1, max = 8, default = 1)
env_text     = input.text("env", default = '{"POSTGRES_USER": "stroppy", "POSTGRES_PASSWORD": "stroppy", "POSTGRES_DB": "stroppy"}')
cmd_text     = input.text("cmd", default = "[]")
data_dir     = input.string("data_dir", max_len = 256, pattern = "^(/[A-Za-z0-9._-]+)*$", default = "/var/lib/postgresql/data")   # empty: no data disk
healthcheck  = input.string("healthcheck", default = "pg_isready -U stroppy -d stroppy")
metrics_port = input.int("metrics_port", min = 0, max = 65535, default = 0)   # 0: the image has no endpoint
metrics_path = input.string("metrics_path", default = "/metrics")
sql_body     = input.text("sql_body", default = "SELECT 1")

# -- The stand: the image on every db machine, its exporter next to it --
def stand(i, env, workload):
    db = role("db", count = i.nodes, size = machines.size(i, "db", "m"), mem = "standard",
              disks = [disk("data", gb = machines.disk_gb(i, "db"), need = workload.data_gb, cls = "ssd", mount = "/data")])
    custom = service("custom", on = db, image = i.image, ports = [i.port],
                     env = json.decode(i.env), cmd = json.decode(i.cmd),
                     ready = i.healthcheck.split() if i.healthcheck else None,
                     restart = "always",
                     # The data directory is a path under the role's data disk, named by its key.
                     mounts = {i.data_dir: "data/custom"} if i.data_dir else {},
                     scrape = ":%d%s" % (i.metrics_port, i.metrics_path) if i.metrics_port > 0 else None)
    out = [db, custom]
    if i.protocol == "pg":
        out.append(service("exporter", on = db, image = postgres_exporter_image, ports = [postgres_exporter_port],
                           env = {"DATA_SOURCE_NAME": "postgresql://%s:%s@127.0.0.1:%d/%s?sslmode=disable" % (i.user, i.password, i.port, i.database)},
                           cmd = postgres_exporter_cmd(), scrape = ":%d/metrics" % postgres_exporter_port,
                           restart = "always", after = [custom]))
    elif i.protocol == "mysql":
        out.append(service("exporter", on = db, image = mysqld_exporter_image, ports = [mysqld_exporter_port],
                           env = {"MYSQLD_EXPORTER_PASSWORD": i.password},
                           cmd = mysqld_exporter_cmd("127.0.0.1:%d" % i.port, i.user),
                           scrape = ":%d/metrics" % mysqld_exporter_port, restart = "always", after = [custom]))
    return out

def client(items, i):
    for item in items:
        if type(item) == "service" and item.key == "custom":
            return item
    fail("missing the custom service")

def login(i):
    return i.user if i.password == "" else i.user + ":" + i.password

# -- The client entry: the URL the launch gave, or the login on the first machine --
def url(st, i):
    if i.url:
        return i.url
    host = st.custom.first().ip
    if i.protocol == "mysql":
        return "%s@tcp(%s:%d)/%s?interpolateParams=true" % (login(i), host, i.port, i.database)
    if i.protocol == "ydb_grpc" or i.protocol == "ydb_grpcs":
        # A YDB URL's scheme is grpc or grpcs, the protocol's own name is not.
        return "%s://%s:%d%s" % (i.protocol[4:], host, i.port, i.database)
    if i.protocol == "picodata":
        return "postgres://%s@%s:%d?sslmode=disable" % (login(i), host, i.port)
    return "postgresql://%s@%s:%d/%s?sslmode=disable" % (login(i), host, i.port, i.database)

def engine(proto):
    protocol = input.choice("protocol", [proto], default = proto)
    return struct(inputs = [protocol, image, port, user, password, database, url_override, nodes,
                            env_text, cmd_text, data_dir, healthcheck, metrics_port, metrics_path] +
                           machines.inputs(["db"], disks = ["db"]),
                  scripts = scripts[proto], driver = drivers[proto], stand = stand, client = client, url = url,
                  # The run table's name of the stand: a CEL expression over the run's inputs.
                  subject = "inputs.image")

def sql_params(script):
    if script == "execute_sql":
        return lambda i: {"sql-body": sql_sections(i.sql_body)}
    return lambda i: {}

pg = engine("pg")
mysql = engine("mysql")
picodata = engine("picodata")
ydb_grpc = engine("ydb_grpc")
ydb_grpcs = engine("ydb_grpcs")
cockroach = engine("cockroach")

# -- The export: one test per script and protocol --
tpcc_pg = benchmark("tpcc_pg", pg, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx"), measure_from = "workload")

tpcb_pg = benchmark("tpcb_pg", pg, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx"), measure_from = "workload")

tpch_pg = benchmark("tpch_pg", pg, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx"), measure_from = "workload")

simple_pg = benchmark("simple_pg", pg, "simple", [], lambda i: 0, sql_params("simple"), measure_from = "workload")

execute_sql_pg = benchmark("execute_sql_pg", pg, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql"), measure_from = "workload")

baseline_pg = benchmark("baseline_pg", pg, "baseline", [], lambda i: 0, sql_params("baseline"), measure_from = "workload")

tpcc_mysql = benchmark("tpcc_mysql", mysql, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx"), measure_from = "workload")

tpcb_mysql = benchmark("tpcb_mysql", mysql, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx"), measure_from = "workload")

tpch_mysql = benchmark("tpch_mysql", mysql, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx"), measure_from = "workload")

simple_mysql = benchmark("simple_mysql", mysql, "simple", [], lambda i: 0, sql_params("simple"), measure_from = "workload")

execute_sql_mysql = benchmark("execute_sql_mysql", mysql, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql"), measure_from = "workload")

baseline_mysql = benchmark("baseline_mysql", mysql, "baseline", [], lambda i: 0, sql_params("baseline"), measure_from = "workload")

tpcc_picodata = benchmark("tpcc_picodata", picodata, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx"), measure_from = "workload")

tpcb_picodata = benchmark("tpcb_picodata", picodata, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx"), measure_from = "workload")

tpch_picodata = benchmark("tpch_picodata", picodata, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx"), measure_from = "workload")

simple_picodata = benchmark("simple_picodata", picodata, "simple", [], lambda i: 0, sql_params("simple"), measure_from = "workload")

execute_sql_picodata = benchmark("execute_sql_picodata", picodata, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql"), measure_from = "workload")

baseline_picodata = benchmark("baseline_picodata", picodata, "baseline", [], lambda i: 0, sql_params("baseline"), measure_from = "workload")

tpcc_ydb_grpc = benchmark("tpcc_ydb_grpc", ydb_grpc, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx"), measure_from = "workload")

tpcb_ydb_grpc = benchmark("tpcb_ydb_grpc", ydb_grpc, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx"), measure_from = "workload")

tpch_ydb_grpc = benchmark("tpch_ydb_grpc", ydb_grpc, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx"), measure_from = "workload")

simple_ydb_grpc = benchmark("simple_ydb_grpc", ydb_grpc, "simple", [], lambda i: 0, sql_params("simple"), measure_from = "workload")

execute_sql_ydb_grpc = benchmark("execute_sql_ydb_grpc", ydb_grpc, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql"), measure_from = "workload")

baseline_ydb_grpc = benchmark("baseline_ydb_grpc", ydb_grpc, "baseline", [], lambda i: 0, sql_params("baseline"), measure_from = "workload")

tpcc_ydb_grpcs = benchmark("tpcc_ydb_grpcs", ydb_grpcs, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx"), measure_from = "workload")

tpcb_ydb_grpcs = benchmark("tpcb_ydb_grpcs", ydb_grpcs, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx"), measure_from = "workload")

tpch_ydb_grpcs = benchmark("tpch_ydb_grpcs", ydb_grpcs, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx"), measure_from = "workload")

simple_ydb_grpcs = benchmark("simple_ydb_grpcs", ydb_grpcs, "simple", [], lambda i: 0, sql_params("simple"), measure_from = "workload")

execute_sql_ydb_grpcs = benchmark("execute_sql_ydb_grpcs", ydb_grpcs, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql"), measure_from = "workload")

baseline_ydb_grpcs = benchmark("baseline_ydb_grpcs", ydb_grpcs, "baseline", [], lambda i: 0, sql_params("baseline"), measure_from = "workload")

tpcc_cockroach = benchmark("tpcc_cockroach", cockroach, "tpcc/tx", [], lambda i: 0, sql_params("tpcc/tx"), measure_from = "workload")

tpcb_cockroach = benchmark("tpcb_cockroach", cockroach, "tpcb/tx", [], lambda i: 0, sql_params("tpcb/tx"), measure_from = "workload")

tpch_cockroach = benchmark("tpch_cockroach", cockroach, "tpch/tx", [], lambda i: 0, sql_params("tpch/tx"), measure_from = "workload")

simple_cockroach = benchmark("simple_cockroach", cockroach, "simple", [], lambda i: 0, sql_params("simple"), measure_from = "workload")

execute_sql_cockroach = benchmark("execute_sql_cockroach", cockroach, "execute_sql", [sql_body], lambda i: 0, sql_params("execute_sql"), measure_from = "workload")

baseline_cockroach = benchmark("baseline_cockroach", cockroach, "baseline", [], lambda i: 0, sql_params("baseline"), measure_from = "workload")

# -- The rest of the catalog's matrix, by protocol --

tpcds_pg = benchmark("tpcds_pg", pg, "tpcds", [], lambda i: 0, sql_params("tpcds"), measure_from = "workload")
# One invocation, as the old run against the image: nothing is loaded apart.
banking_pg = benchmark("banking_pg", pg, "banking", [], lambda i: 0, sql_params("banking"), headline = tps, measure_from = "transfer")
banking_inject_pg = benchmark("banking_inject_pg", pg, "banking/inject", inject_inputs, lambda i: 0, lambda i: inject_parameters(i), headline = tps, measure_from = "transfer")
tpcc_procs_pg = benchmark("tpcc_procs_pg", pg, "tpcc/procs", [], lambda i: 0, sql_params("tpcc/procs"), measure_from = "workload")
tpcb_procs_pg = benchmark("tpcb_procs_pg", pg, "tpcb/procs", [], lambda i: 0, sql_params("tpcb/procs"), measure_from = "workload")

tpcds_mysql = benchmark("tpcds_mysql", mysql, "tpcds", [], lambda i: 0, sql_params("tpcds"), measure_from = "workload")
banking_mysql = benchmark("banking_mysql", mysql, "banking", [], lambda i: 0, sql_params("banking"), headline = tps, measure_from = "transfer")
tpcc_procs_mysql = benchmark("tpcc_procs_mysql", mysql, "tpcc/procs", [], lambda i: 0, sql_params("tpcc/procs"), measure_from = "workload")
tpcb_procs_mysql = benchmark("tpcb_procs_mysql", mysql, "tpcb/procs", [], lambda i: 0, sql_params("tpcb/procs"), measure_from = "workload")

# Picodata loads TPC-DS and runs no query, as the old catalog limited it.
tpcds_picodata = benchmark("tpcds_picodata", picodata, "tpcds", [], lambda i: 0,
                           lambda i: {"no-steps": "validate_answers,workload"}, headline = load_duration)
banking_picodata = benchmark("banking_picodata", picodata, "banking", [], lambda i: 0, sql_params("banking"), headline = tps, measure_from = "transfer")

tpcds_ydb_grpc = benchmark("tpcds_ydb_grpc", ydb_grpc, "tpcds", [], lambda i: 0, sql_params("tpcds"), measure_from = "workload")
banking_ydb_grpc = benchmark("banking_ydb_grpc", ydb_grpc, "banking", [], lambda i: 0, sql_params("banking"), headline = tps, measure_from = "transfer")

tpcds_ydb_grpcs = benchmark("tpcds_ydb_grpcs", ydb_grpcs, "tpcds", [], lambda i: 0, sql_params("tpcds"), measure_from = "workload")
banking_ydb_grpcs = benchmark("banking_ydb_grpcs", ydb_grpcs, "banking", [], lambda i: 0, sql_params("banking"), headline = tps, measure_from = "transfer")

tpcc_procs_cockroach = benchmark("tpcc_procs_cockroach", cockroach, "tpcc/procs", [], lambda i: 0, sql_params("tpcc/procs"), measure_from = "workload")
tpcb_procs_cockroach = benchmark("tpcb_procs_cockroach", cockroach, "tpcb/procs", [], lambda i: 0, sql_params("tpcb/procs"), measure_from = "workload")
