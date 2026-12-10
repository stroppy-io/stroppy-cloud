load("@testing", "t")
load("tpcb.star", "tpcb", "tpcb_procs_orioledb", "tpcb_picodata", "tpcb_cockroach", "tpcb_ydb")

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
    ctx = t.fake_ctx(files = {"/out/report.json": report}, inputs = {"branches": 1, "replicas": 0, "runs": [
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
    ctx = t.fake_ctx(files = {"/out/report.json": report}, inputs = inputs)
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
    ctx = t.fake_ctx(files = {"/out/report.json": report}, inputs = inputs)
    t.run(tpcb_ydb, ctx)
    run = t.calls(ctx, "container")[0]
    args = run["args"]
    url = [a for a in args if a.startswith("url=")][0]
    t.eq(url.startswith("url=grpcs://") and ":2137/Root/stroppy" in url, True)
    t.eq("caCertFile=/certs/ca.crt" in args, True)
    t.eq(run["tls"].group, "ydb")

