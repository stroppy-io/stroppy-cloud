load("@testing", "t")
load("tpcc.star", "tpcc", "tpcc_cockroach", "tpcc_mariadb", "tpcc_mysql", "tpcc_orioledb", "tpcc_picodata", "disk_too_small", "consistency_failed")
load("stroppy/std@v0/machines.star", "buffer_too_large")
load("stroppy/std@v0/workload.star", "delivery", "tuning", report_file = "report")
load("stroppy/picodata@v0/picodata.star", "memtx_too_small", "tier_needs_machines")
load("stroppy/postgres@v0/postgres.star", "postgres")

def test_stand_three_nodes():
    st = t.stand(tpcc, inputs = {"replicas": 2})
    t.eq(st.db.count, 1)
    t.eq(st.db_replica.count, 2)
    t.golden(st, "testdata/stand-3.json")

# A listen block of the proxy's configuration, by name.
def listen_block(conf, name):
    start = conf.index("listen %s\n" % name)
    end = conf.find("\nlisten ", start + 1)
    return conf[start:end if end >= 0 else len(conf)]

# Only the primary carries the section that starts a new cluster. On both
# nodes the one that comes up first becomes the leader, and the proxy's
# write path then has no server: checked on a real Patroni 4.1.5 pair.
def test_only_the_primary_starts_the_patroni_cluster():
    st = t.stand(tpcc, inputs = {"replicas": 1, "ha": "patroni", "haproxy": 1})
    t.eq("bootstrap:\n" in st.postgres.files(st.db.first())[postgres.patroni_conf], True)
    t.eq("bootstrap:\n" in getattr(st, "replica").files(st.db_replica.first())[postgres.patroni_conf], False)

# A failed-over old primary rewinds instead of cloning the new one again,
# and Patroni's cluster starts as the plain server does: data checksums
# (which pg_rewind needs) and the locale the input names.
def test_patroni_rewinds_and_inits_as_the_plain_server():
    st = t.stand(tpcc, inputs = {"replicas": 1, "ha": "patroni", "locale": "en_US.UTF-8"})
    conf = st.postgres.files(st.db.first())[postgres.patroni_conf]
    t.eq("use_pg_rewind: true\n" in conf, True)
    t.eq("    initdb:\n    - data-checksums\n    - locale: en_US.UTF-8\n    - encoding: UTF8\n" in conf, True)
    # Patroni's REST API reports its own state: role, timeline, lag.
    t.eq(st.postgres.scrape, ":8008/metrics")
    t.eq(getattr(st, "replica").scrape, ":8008/metrics")

# Behind Patroni the REST API says who holds which role, so a listener
# names every member and keeps the ones answering for its role: the write
# path follows the primary, whoever it is. Without it the roles are the machines'.
def test_patroni_listeners_name_every_member():
    writers, readers = postgres.proxy_members("primary", "replica", "db", "db_replica", True)
    t.eq([role for _, role in writers], ["db", "db_replica"])
    t.eq([role for _, role in readers], ["db", "db_replica"])
    writers, readers = postgres.proxy_members("primary", "replica", "db", "db_replica", False)
    t.eq([role for _, role in writers], ["db"])
    t.eq([role for _, role in readers], ["db_replica"])

# A listener's servers are the machines of its members, each checked on the
# port the listener names.
def test_listener_names_the_machines_of_its_members():
    def member(name, ip):
        inst = struct(ip = ip, machine = struct(name = name))
        return struct(on = lambda role: struct(instances = lambda: [inst]))
    members = [(member("db-1", "10.0.0.1"), "db"), (member("db_replica-1", "10.0.0.2"), "db_replica")]
    conf = postgres.haproxy_conf([("rw", 5000, members, 8008)], 1800, True)
    block = listen_block(conf, "rw")
    t.eq("    server db-1 10.0.0.1:5432 check port 8008 weight 100\n" in block, True)
    t.eq("    server db_replica-1 10.0.0.2:5432 check port 8008 weight 100\n" in block, True)

# The proxy is ready when every listener has a server that passed its
# check, read from HAProxy's stats socket on loopback; a process that
# listens alone says nothing about a path the workload can take. The
# command was tried on the real haproxy:3.0 image.
def test_proxy_is_ready_when_its_servers_are():
    t.eq(postgres.proxy_ready(), [
        "CMD", "bash", "-ec",
        "haproxy -c -f " + postgres.haproxy_path
        + " && exec 3<>/dev/tcp/127.0.0.1/8406 && printf 'show stat\\n' >&3 && "
        + "cat <&3 | awk -F, '$2==\"BACKEND\" && $18!=\"UP\"{bad=1} END{exit bad}' "
        + "&& exec 4<>/dev/tcp/127.0.0.1/8405",
    ])

def test_refuses_small_disk():
    st = t.bind(tpcc, inputs = {"warehouses": 10000}, db = t.machine(disk_gb = {"data": 100}))
    t.refused(tpcc, st, disk_too_small)

# A disk the launch sizes below what the workload takes is the platform's
# own refusal, on the input that sized it — before anything is created.
def test_refuses_a_disk_below_what_the_load_takes():
    st = t.stand(tpcc, inputs = {"warehouses": 1000}, machines = {"db": {"vcpu": 8, "ram_gb": 32, "disks": {"data": 10}}})
    t.refused(tpcc, st, "disk_below_need")

def test_fails_on_consistency():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": "testdata/report-inconsistent.json"})
    t.failed(tpcc, ctx, consistency_failed)

# The script's own fields reach stroppy as its flags; a strict run records
# its deferred deliveries in the output directory and keeps them as a file.
def test_strict_terminal_model():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report, "/ws/out/tpcc-delivery.jsonl": "{}\n"}, inputs = {
        "warehouses": 2, "replicas": 0, "terminal_model": "strict", "tx_isolation": "serializable",
        "warehouse_start": 3, "pacing": True,
        "runs": [{"name": "main", "vus": 8, "executor": "constant-vus", "duration": seconds(30)}],
    })
    t.run(tpcc, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    for flag in ["--terminal-model=strict", "--tx-isolation=serializable", "--warehouse-start=3", "--pacing=true",
                 "--delivery-results=/out/tpcc-delivery.jsonl", "--scale-factor=2"]:
        t.eq(flag in args, True)
    t.eq([str(c["file"]) for c in t.calls(ctx, "save")], [str(tuning), str(report_file), str(delivery)])

# The stress model writes no deliveries: no flag, no file.
def test_stress_passes_no_delivery_file():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"warehouses": 1, "replicas": 0})
    t.run(tpcc, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq([a for a in args if a.startswith("--delivery-results")], [])

# A workload's data must fit the memory engine of tier default. Under auto
# tuning the engine is the arena a machine's RAM holds, not the size the
# form shows: a hundred warehouses stand on a machine whose RAM holds
# them, and the instances and the arena follow the machine the launch gives.
def test_picodata_data_fits_the_memory_engine():
    st = t.stand(tpcc_picodata, inputs = {"warehouses": 100, "instances_per_machine": 0},
                 machines = {"db": {"vcpu": 16, "ram_gb": 64}})
    t.eq(st.db.vcpu, 16)
    # With no number given, an instance per vCPU of the machine, each a
    # service of its own.
    t.eq(getattr(st, "picodata_2").count, 1)

# Picodata keeps a workload's data in the arenas of tier default only: a
# thousand warehouses of TPC-C (100 GB) fit twenty arenas and not one,
# whatever other tiers the launch adds beside it.
def test_picodata_data_fits_tier_default():
    beside = [{"name": "default", "instances": 1}, {"name": "other", "instances": 30}]
    t.refused(tpcc_picodata, t.bind(tpcc_picodata, inputs = {"warehouses": 1000, "tiers": beside}), memtx_too_small)
    st = t.stand(tpcc_picodata, inputs = {"warehouses": 1000, "tiers": [{"name": "default", "instances": 20}]})
    t.eq(getattr(st, "picodata_20").count, 1)   # twenty instances stand

# A tier's replica sets need as many machines as the replication factor:
# refused before anything is bound, in words.
def test_picodata_tier_needs_its_machines():
    tiers = [{"name": "default", "instances": 2, "replication_factor": 2}]
    t.refused(tpcc_picodata, t.bind(tpcc_picodata, inputs = {"warehouses": 1, "instances_per_machine": 2, "tiers": tiers}),
              tier_needs_machines)
    st = t.stand(tpcc_picodata, inputs = {"warehouses": 1, "instances_per_machine": 1, "tiers": tiers})
    t.eq(st.db.count, 2)

# The server holds the connections of the client's pool, not one per
# virtual user: eight per database vCPU at most (the fixture's 4 vCPU: 32),
# twenty more for the exporters, Patroni and a psql, rounded up to 50,
# never below 100 — as the client's pool is sized (stroppy/std runs).
def test_the_server_holds_the_pool_not_every_virtual_user():
    st = t.stand(tpcc, inputs = {"runs": [{"name": "big", "vus": 1000, "duration": seconds(60)}]})
    conf = st.postgres.files(st.db.first())[postgres.pg_conf]
    t.eq("max_connections = 100\n" in conf, True)

# TPC-C runs on Picodata 25.3 (stroppy 6.7.1 on 25.3.8): no refusal.
def test_picodata_25_3_runs_tpc_c():
    t.stand(tpcc_picodata, inputs = {"version": "25.3"})

# A memory the launch fixes for the engine must leave its machine a
# reserve: a buffer over the machine's RAM refuses the launch before a
# machine is created.
def test_a_fixed_buffer_must_fit_the_machine():
    for test, too_big in [
        (tpcc_mysql, {"buffer_pool": "fixed", "buffer_pool_mb": 65536}),
        (tpcc_mariadb, {"buffer_pool": "fixed", "buffer_pool_mb": 65536}),
        (tpcc_orioledb, {"main_buffers_mb": 65536}),
        (tpcc_picodata, {"tuning": "stock", "memtx_memory_mb": 65536}),
    ]:
        t.refused(test, t.bind(test, inputs = too_big), buffer_too_large)

# The run keeps its engine's tuning as the servers took it: every config
# file of the stand's services, once, under its service and path, for the
# overview's tuning section.
def test_the_run_saves_the_engines_tuning():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"warehouses": 1, "replicas": 1})
    t.run(tpcc, ctx)
    saved = [c for c in t.calls(ctx, "save") if str(c["file"]) == str(tuning)]
    t.eq(len(saved), 1)
    text = saved[0]["content"]["text"]
    t.eq("# postgres: /etc/stroppy/postgresql.conf\n" in text, True)
    t.eq("shared_buffers" in text, True)
    # The replica took the primary's very file: it is shown once.
    t.eq(text.count("/etc/stroppy/postgresql.conf\n"), 1)
    # An exporter's queries are no tuning.
    t.eq("# exporter:" in text, False)

# CockroachDB keeps its tuning in its start flags and its cluster settings:
# the flags come from the engine, the settings file from its init job.
def test_cockroachs_tuning_is_its_flags_and_settings():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"warehouses": 1})
    t.run(tpcc_cockroach, ctx)
    text = [c for c in t.calls(ctx, "save") if str(c["file"]) == str(tuning)][0]["content"]["text"]
    t.eq("# cockroach start\n" in text, True)
    t.eq("--cache=" in text, True)
    t.eq("# cockroach_init: /etc/stroppy/settings.sql\n" in text, True)
    # An empty file (no init_sql given) is no block.
    t.eq(".sql\n\n" in text or text.endswith(".sql"), False)
