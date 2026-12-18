load("@testing", "t")
load("tpcb.star", "tpcb", "tpcb_procs_orioledb", "tpcb_picodata", "tpcb_cockroach", "tpcb_ydb")
load("stroppy/std@v0/haproxy.star", "IDLE_TIMEOUT_S")
load("stroppy/std@v0/workload.star", "failed_iterations", "failed_queries", "retries")
load("stroppy/std@v0/runs.star", "url_with", "runs")
load("stroppy/mysql@v0/mysql.star", "conf_path", "replica_ready", "server_ready")
load("tpcb.star", "tpcb_mariadb", "tpcb_mysql")

def test_one_branch_on_a_single_primary():
    st = t.stand(tpcb, inputs = {"branches": 1, "replicas": 0})
    t.eq(st.db.count, 1)
    t.eq(len(st.runner.all()), 1)

def test_procedures_on_orioledb():
    st = t.stand(tpcb_procs_orioledb, inputs = {"branches": 4})
    t.eq(st.db.count, 1)

# stroppy's Picodata driver builds a pgx pool from the postgres block
# (pkg/driver/picodata uses postgres/pool): auto tuning sizes it there.
def test_picodata_pool_rides_the_postgres_block():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcb/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"branches": 1, "runs": [
        {"name": "vus12", "vus": 12, "executor": "constant-vus", "duration": seconds(30)}]})
    t.run(tpcb_picodata, ctx)
    args = t.calls(ctx, "container")[-1]["args"]
    t.eq("postgres.maxConns=12" in args, True)
    t.eq(len([a for a in args if a.startswith("sql.")]), 0)

# A series of runs is one stroppy invocation per run, each its own load and
# measurement windows, named after the run; what only a config file carries
# (the seed) rides in a file of the run that sets it.
def test_a_series_of_runs():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcb/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"branches": 1, "replicas": 0, "runs": [
        {"name": "vus8", "vus": 8, "executor": "constant-vus", "duration": seconds(30)},
        {"name": "vus16", "vus": 16, "executor": "constant-vus", "duration": seconds(60), "seed": 7,
         "no_steps": ["drop_schema"], "extra_params": {"retry-attempts": "5"}},
    ]})
    windows = t.run(tpcb, ctx)
    t.eq([w["name"] for w in windows], ["vus8", "vus8", "vus16", "vus16"])
    runs = t.calls(ctx, "container")
    t.eq([c["name"] for c in runs], ["vus8", "vus16"])
    first, second = runs[0]["args"], runs[1]["args"]
    t.eq(first[first.index("--vus") + 1], "8")
    t.eq(second[second.index("--vus") + 1], "16")
    t.eq(second[second.index("--duration") + 1], "1m0s")
    t.eq(second[second.index("--no-steps") + 1], "drop_schema")
    t.eq("--retry-attempts=5" in second, True)
    # tuning auto: a pool connection per virtual user of the run's peak.
    t.eq("postgres.maxConns=16" in second, True)
    t.eq("-f" in first, False)
    t.eq(second[second.index("-f") + 1], "/stroppy/config.json")
    t.eq(json.decode(runs[1]["files"]["/stroppy/config.json"]), {"version": "1", "global": {"seed": 7}})

# Stroppy exports over HTTP behind a URL (plain when the URL is) and over
# gRPC behind a host:port; the headers ride as its comma-separated list.
def test_the_exporter_s_form():
    t.eq(runs.otlp_export("http://127.0.0.1:43127"), {"otlpHttpEndpoint": "127.0.0.1:43127", "otlpEndpointInsecure": True})
    t.eq(runs.otlp_export("https://otel.example"), {"otlpHttpEndpoint": "otel.example"})
    t.eq(runs.otlp_export("otel:4317"), {"otlpGrpcEndpoint": "otel:4317"})

# The machine's collector is in the config of every run: the progress and
# latency series that open the measure window and feed the live charts ride
# its exporter. With no collector a run carries no config of its own.
def test_the_config_carries_the_collector():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcb/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    files = {"/ws/out/report.json": report}
    inputs = {"branches": 1, "replicas": 0}
    ctx = t.fake_ctx(files = files, inputs = inputs, collector = "http://127.0.0.1:43127")
    t.run(tpcb, ctx)
    exported = t.calls(ctx, "container")[0]
    t.eq(exported["args"][exported["args"].index("-f") + 1], "/stroppy/config.json")
    t.eq(json.decode(exported["files"]["/stroppy/config.json"]),
         {"version": "1", "global": {"exporter": {"name": "otlp", "otlpExport": {"otlpHttpEndpoint": "127.0.0.1:43127", "otlpEndpointInsecure": True}}}})
    bare = t.fake_ctx(files = files, inputs = inputs)
    t.run(tpcb, bare)
    t.eq("-f" in t.calls(bare, "container")[0]["args"], False)

# The launch gives every role its machine; the stand reads it, it names none.
def test_machines_come_from_the_launch():
    machines = {"db": {"vcpu": 32, "ram_gb": 128}, "db_replica": {"vcpu": 16, "ram_gb": 64}}
    st = t.stand(tpcb, inputs = {"branches": 1, "replicas": 1}, machines = machines)
    t.eq(st.db.vcpu, 32)
    t.eq(st.db.ram_gb, 128.0)
    t.eq(st.db_replica.vcpu, 16)

# A MariaDB stand takes the launch's machines and disk, as MySQL's does.
def test_mariadb_machines_come_from_the_launch():
    machines = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 500}}, "db_replica": {"vcpu": 16, "ram_gb": 64}}
    st = t.stand(tpcb_mariadb, inputs = {"branches": 1, "replicas": 1}, machines = machines)
    t.eq(st.db.vcpu, 32)
    t.eq(st.db.first().disk("data").gb, 500.0)
    t.eq(st.db_replica.vcpu, 16)

# A SQL limit of the launch wins over the tuned one; stock tuning sets only
# what the launch names.
def test_picodata_sql_limits():
    cmd = t.stand(tpcb_picodata, inputs = {"branches": 1, "tuning": "stock", "sql_motion_row_max": 777}).picodata_init.cmd
    t.eq("sql_motion_row_max = 777" in cmd[1], True)
    t.eq("sql_runtime_concurrency_max" in cmd[1], False)
    tuned = t.stand(tpcb_picodata, inputs = {"branches": 1, "sql_storage_cache_size_max_mb": 64}).picodata_init.cmd
    t.eq("sql_storage_cache_size_max = %d" % (64 << 20) in tuned[1], True)
    t.eq("sql_runtime_concurrency_max = 50" in tuned[1], True)

# The init job's script is lines: a shell reads its statements one by one,
# and every limit the launch names is on a line of its own.
def test_picodata_init_script_is_lines():
    script = t.stand(tpcb_picodata, inputs = {"branches": 1}).picodata_init.cmd[1]
    lines = [line for line in script.split("\n") if line]
    t.eq(lines[0], "set -e")
    t.eq(lines[-1], "while true; do sleep 3600; done")
    t.eq(lines[-2], "touch /tmp/stroppy-init-done")
    t.eq("sql_runtime_concurrency_max = 50" in lines[1], True)
    # The console reads a command ended by a newline: printf's format has one.
    t.eq(lines[1].startswith("printf '%s\\n' '\\lua' 'assert(pico.sql("), True)

# A secure CockroachDB: the nodes and the init job are members of the run's
# TLS group, stroppy connects with root's client certificate and verifies
# the node; a locality per node reaches its start command.
def test_secure_cockroach():
    inputs = {"branches": 1, "nodes": 3, "secure": True, "locality": ["zone=a", "zone=b", "zone=c"]}
    st = t.stand(tpcb_cockroach, inputs = inputs)
    t.eq(st.cockroach.tls.group, "crdb")
    t.eq(st.cockroach_init.tls.user, "root")
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcb/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = inputs)
    t.run(tpcb_cockroach, ctx)
    run = t.calls(ctx, "container")[0]
    t.eq(run["tls"].user, "root")
    url = [a for a in run["args"] if a.startswith("url=")][0]
    t.eq("sslmode=verify-full" in url and "sslcert=/certs/client.root.crt" in url, True)

# YDB over grpcs behind HAProxy: the database nodes join the run's TLS
# group, stroppy dials the proxy with the run's CA.
def test_ydb_grpcs_behind_haproxy():
    inputs = {"branches": 1, "grpcs": True, "haproxy": 1}
    st = t.stand(tpcb_ydb, inputs = inputs)
    t.eq(st.ydb.tls.group, "ydb")
    t.eq(getattr(st, "proxy").count, 1)   # declared only behind HAProxy: read by name
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcb/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = inputs)
    t.run(tpcb_ydb, ctx)
    run = t.calls(ctx, "container")[0]
    args = run["args"]
    url = [a for a in args if a.startswith("url=")][0]
    t.eq(url.startswith("url=grpcs://") and ":2137/Root/stroppy" in url, True)
    t.eq("caCertFile=/certs/ca.crt" in args, True)
    t.eq(run["tls"].group, "ydb")


# A proxy's timeouts are inactivity timers: a load or a long query is
# silent for minutes, so they follow the bound of a run with its load, not
# the duration of its measurement (a minute by default).
def _server_timeout(st):
    # The proxy is declared only behind `haproxy`: read by name.
    proxy = getattr(st, "haproxy")
    config = proxy.files(proxy.all()[0])
    text = [v for v in config.values() if "timeout server" in v][0]
    return int(text.split("timeout server ")[1].split("s")[0])

# A proxy never cuts a long silent query: every engine's HAProxy waits as
# long as HAProxy can.
def test_proxies_never_cut_a_long_query():
    inputs = {"branches": 1, "haproxy": 1}
    for test in [tpcb, tpcb_procs_orioledb, tpcb_ydb, tpcb_cockroach]:
        t.eq(_server_timeout(t.stand(test, inputs = inputs)), IDLE_TIMEOUT_S)
    # HAProxy's timers are 32-bit milliseconds.
    t.eq(IDLE_TIMEOUT_S * 1000 < 2147483647, True)

# A streaming replica is ready when its two threads run and the primary's
# database has arrived. MariaDB runs without the performance schema: its
# threads are read from SHOW SLAVE STATUS.
def test_a_replica_is_ready_when_its_threads_run():
    plain = struct(replication = "async")
    maria = replica_ready(plain, True)
    t.eq(maria[0], "CMD-SHELL")
    t.eq([word in maria[1] for word in ["SHOW SLAVE STATUS", "Slave_IO_Running: Yes", "Slave_SQL_Running: Yes", "SCHEMA_NAME='stroppy'"]],
         [True, True, True, True])
    t.eq("performance_schema" in maria[1], False)
    mysql = replica_ready(plain, False)[1]
    t.eq([word in mysql for word in ["performance_schema.replication_connection_status", "performance_schema.replication_applier_status", "SCHEMA_NAME='stroppy'"]],
         [True, True, True])
    t.eq("SHOW SLAVE STATUS" in mysql, False)
    # Under semi-sync the replica sends the ack, and the primary waits for it.
    semi = replica_ready(struct(replication = "semi_sync"), True)[1]
    t.eq("RPL_SEMI_SYNC_SLAVE_STATUS" in semi and "information_schema.GLOBAL_STATUS" in semi, True)
    t.eq("information_schema.GLOBAL_STATUS" in maria[1], False)
    t.eq("Rpl_semi_sync_replica_status" in replica_ready(struct(replication = "semi_sync"), False)[1], True)
    t.eq("rpl_semi_sync_master_enabled" in server_ready(struct(replication = "semi_sync"), True)[1], True)
    t.eq("rpl_semi_sync_source_enabled" in server_ready(struct(replication = "semi_sync"), False)[1], True)

# MariaDB's semi-synchronous replication is built into the server (10.3.3+):
# the configuration itself turns it on, on each side of its own role, and
# off under the other replications. Checked on a real 11.4 and 10.11 pair:
# a commit waits for the replica's acknowledgement up to the timeout.
def test_mariadb_semi_sync_is_switched_on_by_the_configuration():
    def conf(st, name):
        service = getattr(st, name)
        return service.files(service.all()[0].machine)[conf_path]

    st = t.stand(tpcb_mariadb, inputs = {"branches": 1, "replicas": 1, "replication": "semi_sync"})
    t.eq("rpl_semi_sync_master_enabled = ON\n" in conf(st, "server"), True)
    t.eq("rpl_semi_sync_slave_enabled = ON\n" in conf(st, "replica_2"), True)
    st = t.stand(tpcb_mariadb, inputs = {"branches": 1, "replicas": 1, "replication": "async"})
    t.eq("rpl_semi_sync_master_enabled = OFF\n" in conf(st, "server"), True)
    t.eq("rpl_semi_sync_slave_enabled = OFF\n" in conf(st, "replica_2"), True)

# A driver takes the first value of a URL option: the connection's option
# replaces the one the engine's URL carries, it is not appended to it.
def test_connection_options_replace_the_url_s():
    url = "postgresql://root@10.0.0.1:26257/defaultdb?sslmode=disable"
    t.eq(url_with(url, None), url)
    t.eq(url_with(url, {"sslmode": "require", "application_name": "stroppy"}),
         "postgresql://root@10.0.0.1:26257/defaultdb?sslmode=require&application_name=stroppy")
    t.eq(url_with("u:p@tcp(10.0.0.1:3306)/bench", {"charset": "utf8mb4"}),
         "u:p@tcp(10.0.0.1:3306)/bench?charset=utf8mb4")
    # A value is percent-encoded, as the driver decodes it: a space, an `&`,
    # a `#` or a `%` in a name would otherwise end the option or the query.
    t.eq(url_with(url, {"application_name": "contract test"}),
         "postgresql://root@10.0.0.1:26257/defaultdb?sslmode=disable&application_name=contract%20test")
    t.eq(url_with(url, {"application_name": "a&b#c=d%e"}),
         "postgresql://root@10.0.0.1:26257/defaultdb?sslmode=disable&application_name=a%26b%23c%3Dd%25e")
    t.eq(url_with(url, {"application_name": "тест"}),
         "postgresql://root@10.0.0.1:26257/defaultdb?sslmode=disable&application_name=%D1%82%D0%B5%D1%81%D1%82")

# PgBouncer without HAProxy sits next to the primary under Patroni too, as
# under the plain topology: the workload then reaches that node, as it would
# without a pooler.
def test_pgbouncer_next_to_the_patroni_primary():
    st = t.stand(tpcb, inputs = {"branches": 1, "ha": "patroni", "replicas": 1, "pgbouncer": True, "haproxy": 0})
    # The pooler is declared only with PgBouncer on: read by name.
    t.eq(getattr(st, "pgbouncer").count, 1)
    t.eq(st.postgres.count, 1)

# A larger disk is the launch's to give; one below what the workload takes
# is the platform's refusal, before anything is bound.
def test_a_larger_disk_is_the_launch_s_to_give():
    st = t.stand(tpcb, inputs = {"branches": 1}, machines = {"db": {"vcpu": 8, "ram_gb": 32, "disks": {"data": 2000}}})
    t.eq(st.db.first().disk("data").gb, 2000.0)

# The tiers of the launch reach the cluster configuration as the old form
# typed them, and under tuning auto on 26.2 a commit waits for the WAL's
# fsync, as the other engines' commits do.
def _tier_config(version, tuning, tiers):
    st = t.stand(tpcb_picodata, inputs = {"branches": 1, "version": version, "tuning": tuning, "tiers": tiers})
    files = st.picodata.files(st.picodata.all()[0].machine)
    return json.decode([v for k, v in files.items() if k.endswith(".yaml")][0])["cluster"]["tier"]

def test_picodata_tiers_reach_the_cluster():
    tiers = [{"name": "default", "instances": 2},
             {"name": "cold", "instances": 4, "replication_factor": 2, "can_vote": False, "bucket_count": 777,
              "replication_mode": "sync"}]
    one = [{"name": "default", "instances": 2}]
    tier = _tier_config("26.2", "auto", tiers)
    t.eq([tier["default"]["wal_mode"], tier["default"]["replication_mode"]], ["fsync", "async"])
    t.eq([tier["cold"]["wal_mode"], tier["cold"]["replication_mode"], tier["cold"]["bucket_count"], tier["cold"]["can_vote"], tier["cold"]["replication_factor"]],
         ["fsync", "sync", 777, False, 2])
    t.eq(_tier_config("25.3", "auto", one)["default"].get("wal_mode"), None)   # no such key before 26.2
    t.eq(_tier_config("26.2", "stock", one)["default"]["wal_mode"], "write")

# The preparation of a server with an extension stops at its first failing
# step: the server must not start without the extension the workload asks
# for.
def test_the_install_script_stops_at_a_failure():
    st = t.stand(tpcb, inputs = {"branches": 1, "extensions": ["vector", "pg_cron"]})
    script = st.postgres.entrypoint[2]
    t.eq(script.startswith("set -e\napt-get update"), True)
    t.eq("postgresql-$PG_MAJOR-pgvector" in script and "postgresql-$PG_MAJOR-cron" in script, True)

# Under auto tuning every engine's database machines get the same host
# profile (stroppy/std host.star); YDB's asks THP by madvise and overcommit.
def test_engines_share_the_host_profile():
    t.golden(t.stand(tpcb_cockroach, inputs = {"branches": 1}), "testdata/stand-cockroach.json")
    t.golden(t.stand(tpcb_picodata, inputs = {"branches": 1}), "testdata/stand-picodata.json")
    t.golden(t.stand(tpcb_ydb, inputs = {"branches": 1}), "testdata/stand-ydb.json")

# The report's counters are measures of their own: failed iterations,
# failed queries and retries are read on the results and compared across
# runs, not only summed into errors.
def test_the_reports_counters_are_measures():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcb/tx", "status": "completed_with_errors",
                          "measurement_seconds": 30, "metrics": {},
                          "errors": {"terminal_errors": 0, "failed_iterations": 4, "failed_queries": 7, "retry_attempts": 12}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report})
    t.run(tpcb, ctx)
    values = t.calls(ctx, "record")[-1]["values"]
    t.eq(values.get(failed_iterations), 4)
    t.eq(values.get(failed_queries), 7)
    t.eq(values.get(retries), 12)
