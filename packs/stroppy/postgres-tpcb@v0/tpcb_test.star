load("@testing", "t")
load("tpcb.star", "tpcb", "tpcb_procs_orioledb", "tpcb_picodata", "tpcb_cockroach", "tpcb_ydb")
load("stroppy/std@v0/haproxy.star", "proxy_timeout")
load("stroppy/std@v0/runs.star", "url_with")

def test_one_branch_on_a_single_primary():
    st = t.stand(tpcb, inputs = {"branches": 1, "replicas": 0})
    t.eq(st.db.count, 1)
    t.eq(len(st.runner.all()), 1)

def test_procedures_on_orioledb():
    st = t.stand(tpcb_procs_orioledb, inputs = {"branches": 4})
    t.eq(st.db.count, 1)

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

# The launch sets a role's machine class and data disk over the engine's.
def test_machine_sizes_from_the_launch():
    st = t.stand(tpcb, inputs = {"branches": 1, "replicas": 1, "db_size": "xl", "db_replica_size": "l"})
    t.eq(st.db.size, "xl")
    t.eq(st.db_replica.size, "l")
    t.eq(t.stand(tpcb, inputs = {"branches": 1, "replicas": 0}).db.size, "m")

# A SQL limit of the launch wins over the tuned one; stock tuning sets only
# what the launch names.
def test_picodata_sql_limits():
    cmd = t.stand(tpcb_picodata, inputs = {"branches": 1, "tuning": "stock", "sql_motion_row_max": 777}).picodata_init.cmd
    t.eq("sql_motion_row_max = 777" in cmd[1], True)
    t.eq("sql_runtime_concurrency_max" in cmd[1], False)
    tuned = t.stand(tpcb_picodata, inputs = {"branches": 1, "sql_storage_cache_size_max_mb": 64}).picodata_init.cmd
    t.eq("sql_storage_cache_size_max = %d" % (64 << 20) in tuned[1], True)
    t.eq("sql_runtime_concurrency_max = 50" in tuned[1], True)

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

def test_proxy_timeouts_outlast_the_load():
    inputs = {"branches": 1, "haproxy": 1}
    for test in [tpcb, tpcb_ydb, tpcb_cockroach]:
        t.eq(_server_timeout(t.stand(test, inputs = inputs)) >= 1800, True)

# The bound of a run with its load, never below half an hour or above a day.
def test_proxy_timeout_of_a_bound():
    t.eq(proxy_timeout(struct()), 1800)
    t.eq(proxy_timeout(struct(segment_bound_s = 1890)), 1890)
    t.eq(proxy_timeout(struct(segment_bound_s = 60)), 1800)
    t.eq(proxy_timeout(struct(segment_bound_s = 200000)), 86400)

# A driver takes the first value of a URL option: the connection's option
# replaces the one the engine's URL carries, it is not appended to it.
def test_connection_options_replace_the_url_s():
    url = "postgresql://root@10.0.0.1:26257/defaultdb?sslmode=disable"
    t.eq(url_with(url, None), url)
    t.eq(url_with(url, {"sslmode": "require", "application_name": "stroppy"}),
         "postgresql://root@10.0.0.1:26257/defaultdb?sslmode=require&application_name=stroppy")
    t.eq(url_with("u:p@tcp(10.0.0.1:3306)/bench", {"charset": "utf8mb4"}),
         "u:p@tcp(10.0.0.1:3306)/bench?charset=utf8mb4")

# PgBouncer without HAProxy sits next to the primary under Patroni too, as
# under the plain topology: the workload then reaches that node, as it would
# without a pooler.
def test_pgbouncer_next_to_the_patroni_primary():
    st = t.stand(tpcb, inputs = {"branches": 1, "ha": "patroni", "replicas": 1, "pgbouncer": True, "haproxy": 0})
    # The pooler is declared only with PgBouncer on: read by name.
    t.eq(getattr(st, "pgbouncer").count, 1)
    t.eq(st.postgres.count, 1)

# A larger disk is the launch's to give; one below the engine's size for the
# workload fails the stand (`machines.disk_gb`), before anything is bound.
def test_a_larger_disk_is_the_launch_s_to_give():
    st = t.stand(tpcb, inputs = {"branches": 1, "db_disk_gb": 2000})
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
