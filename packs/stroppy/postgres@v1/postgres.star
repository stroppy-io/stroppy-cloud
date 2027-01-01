# PostgreSQL, one server. It knows the product: images, ports, readiness,
# metrics, a configuration that fits the machine. What it offers beside
# postgres(...) is for its kin: patroni, and the forks.
load("@stand", "service")
load("@test", "input", "pick")
load("postgres_names.star", "common", "own")
load("postgres_queries.star", asked = "queries_of")
load("stroppy/std@v1", "product", "to")

PORT = 5432
_exporter_port = 9187
_dir = "/etc/stroppy/"
CONF, HBA = _dir + "postgresql.conf", _dir + "pg_hba.conf"
DATA = "/var/lib/postgresql/data"
# The most /dev/shm may take, not a reserve: sixteen workers share one hash there.
SHM_MB = 65536

# A stand is throwaway and private to its run: nothing here is a secret.
login = struct(user = "postgres", password = "stroppy_postgres", database = "postgres")
replication = struct(user = "replicator", password = "stroppy_replication")

# For a database of a few megabytes, a catalogue or a list of names, on a
# machine that has other work: the tuning gives a server the whole machine.
modest = {"shared_buffers": "1GB", "effective_cache_size": "4GB"}

# -- What it offers to a form. A field is asked only by the test that lists
# it, and brings its words along. --
fields = struct(version = input.choice("version", ["15", "16", "17", "18"], default = "17", facet = "system"))

# How stroppy speaks to it.
client = struct(driver = "pg", pool = "postgres", options = {})

# What the Metrics tab of a run watches on a PostgreSQL server: sessions by
# state, the cache hit ratio in percent, rows read and written per second,
# replication lag. Each is a pick of the tab's explorer.
metrics = [
    # The sessions are counted, not summed up over time: the name's _count is no counter.
    pick("pg_sessions", name = "pg_stat_activity_count", fn = "value", by = ["state"]),
    pick("pg_cache", expr = "100 * sum(rate(pg_stat_database_blks_hit[1m])) / "
         + "(sum(rate(pg_stat_database_blks_hit[1m])) + sum(rate(pg_stat_database_blks_read[1m])))"),
    # The lines are joined with the query's `or`: Starlark's `or` between two
    # literals answers the first one alone.
    pick("pg_rows", expr = " or ".join([
         'label_replace(sum(rate(pg_stat_database_tup_returned[1m])), "rows", "returned", "", "")',
         'label_replace(sum(rate(pg_stat_database_tup_fetched[1m])), "rows", "fetched", "", "")',
         'label_replace(sum(rate(pg_stat_database_tup_inserted[1m])) + sum(rate(pg_stat_database_tup_updated[1m])) + sum(rate(pg_stat_database_tup_deleted[1m])), "rows", "written", "", "")'])),
    pick("pg_lag", name = "pg_replication_lag_seconds", agg = "max"),
    # What the busy sessions wait for: a lock, the disk, the log.
    pick("pg_waits", expr = 'sum by (wait_event_type, wait_event) (pg_stat_activity_count{state="active"}) > 0'),
    pick("pg_io", expr = " or ".join([
         'label_replace(sum(rate(pg_stat_database_blk_read_time[1m])) / 1000, "blocks", "read", "", "")',
         'label_replace(sum(rate(pg_stat_database_blk_write_time[1m])) / 1000, "blocks", "write", "", "")'])),
    pick("pg_temp", expr = "sum(rate(pg_stat_database_temp_bytes[1m]))"),
    pick("pg_oldest", expr = "max(pg_stat_activity_max_tx_duration)"),
]

# -- The configuration --
def known(version, settings):
    """Refuses a setting PostgreSQL does not have while the stand is put
    together, before any machine exists. An extension's own (with a dot) is
    the extension's to check."""
    names = common + own[version]
    for name in settings:
        if name not in names and "." not in name:
            fail("PostgreSQL %s has no setting %s" % (version, name))

def _least(a, b):
    return a if a < b else b

def _most(a, b):
    return a if a > b else b

def analytic(m, version, queries, buffers_mb):
    """What replaces it when `queries` analytic queries run at once: half of
    what the buffers and the system leave goes to sorts and hashes, by three
    in every process of every query, the other half stays the page cache."""
    ram, cpu = int(m.hardware.ram_gb * 1024), int(m.hardware.cpu)
    gather = _least(cpu, _least(16, _most(4, cpu // 2)))
    processes = queries + _least(queries * gather, cpu)
    free = ram - buffers_mb - _most(2048, ram // 10)
    # A hash takes twice the work_mem: hash_mem_multiplier.
    work = _most(16, free // (2 * processes * 3 * 2) // 8 * 8)
    out = {"max_parallel_workers_per_gather": gather, "max_parallel_workers": cpu, "work_mem": "%dMB" % work,
           "default_statistics_target": 500, "jit": "off"}
    return out

def tuned(m, version, clients, disk = None, queries = 0, wal = None):
    """What fits the machine (docs/tuning/postgres.md): a quarter of the
    memory as shared buffers, checkpoints by the timer, an SSD's planner
    costs, room for the clients, an autovacuum that keeps up. queries:
    analytic ones at once, none for transactions."""
    ram, cpu = int(m.hardware.ram_gb * 1024), int(m.hardware.cpu)
    shared = ram // 4 - ram // 4 % 128
    depth = 64 if version == "18" else 200
    out = {
        "shared_buffers": "%dMB" % shared, "effective_cache_size": "%dMB" % (ram * 3 // 4), "work_mem": "16MB",
        "maintenance_work_mem": "%dMB" % _least(2048, _most(64, ram // 16)), "huge_pages": "try",
        # At its own 16 MB sessions of a large machine wait for each other to empty it.
        "wal_buffers": "%dMB" % _most(16, _least(256, shared // 32)),
        "checkpoint_timeout": 900, "checkpoint_completion_target": 0.9, "wal_compression": "lz4",
        "random_page_cost": 1.1, "effective_io_concurrency": depth, "maintenance_io_concurrency": depth,
        "max_connections": _most(100, clients + 30), "max_worker_processes": _most(8, cpu), "max_parallel_workers": _most(8, cpu),
        "autovacuum_naptime": 10, "autovacuum_vacuum_scale_factor": 0.05, "autovacuum_analyze_scale_factor": 0.02,
        "autovacuum_max_workers": 5, "autovacuum_vacuum_cost_limit": 2000,
        # Without it each of the five takes the maintenance memory.
        "autovacuum_work_mem": "%dMB" % _least(1024, _most(64, ram // 64)),
        "max_parallel_maintenance_workers": _least(4, _most(2, cpu // 2)),
    }
    if wal or disk:
        # A disk of its own is the journal's to fill: half of it between
        # checkpoints, and nearly all the rest for a standby that fell behind.
        # Past that the standby is given up: without a limit its slot holds
        # the journal until the disk is full, and then the primary stops.
        whole = int((m.disk(wal) if wal else m.disk(disk)).gb) * 1024
        size = _most(2048, whole // 2 if wal else _least(262144, whole // 10))
        kept = _most(2048, whole * 45 // 100 if wal else whole // 4)
        out.update({"max_wal_size": "%dMB" % size, "min_wal_size": "%dMB" % (size // 4), "max_slot_wal_keep_size": "%dMB" % kept})
    if wal:
        # The journal then holds the longest interval TPC-C allows; every
        # checkpoint makes it carry whole pages again.
        out["checkpoint_timeout"] = 1800
    if version == "18":
        out["io_workers"] = _most(3, cpu // 4)
    if queries:
        out.update(analytic(m, version, queries, shared))
    else:
        # At its own pace (100 pages in 0.2 s) sessions wrote the pages out
        # themselves, and each waited for the disk.
        out.update({"bgwriter_delay": "10ms", "bgwriter_lru_maxpages": 1000, "bgwriter_lru_multiplier": 4})
    return out

def settings_of(m, version, clients, disk, given, queries = 0, wal = None):
    """The whole configuration: what fits the machine, the test's own over it."""
    out = {"listen_addresses": "'*'", "port": PORT, "timezone": "'UTC'", "lc_messages": "'C'",
           "shared_preload_libraries": "'pg_stat_statements'", "track_io_timing": "on", "track_wal_io_timing": "on"}
    out.update(tuned(m, version, clients, disk, queries, wal))
    out.update(given)
    return out

def text_of(settings):
    return "".join(["%s = %s\n" % (name, settings[name]) for name in sorted(settings)])

hba_text = "\n".join([
    "local all all trust", "host all all 127.0.0.1/32 trust", "host all all ::1/128 trust", "host all all 0.0.0.0/0 scram-sha-256",
    "host replication %s 0.0.0.0/0 scram-sha-256" % replication.user, "",
])

def pages_of(version, clients, disk, given):
    """How many 2 MB huge pages the server's shared memory takes, a tenth
    over; for database_host(huge_pages = ...)."""
    def of(m):
        shared = str(settings_of(m, version, clients, disk, given)["shared_buffers"])
        if shared.endswith("GB"):
            mb = int(shared[:-2]) * 1024
        elif shared.endswith("MB"):
            mb = int(shared[:-2])
        else:
            return 0
        return mb * 11 // 20 + 64

    return of

# -- Its metrics --
# Without long_running_transactions: it fails on every scrape while nothing
# runs, and pg_stat_activity has the age of the oldest one.
_collectors = ["--collector." + name for name in [
    "database_wraparound", "postmaster", "process_idle", "stat_activity_autovacuum", "stat_checkpointer",
    "stat_statements", "stat_statements.include_query", "stat_wal_receiver", "statio_user_indexes",
]] + ["--collector.stat_statements.query_length=200"]
_queries = _dir + "queries.yaml"
queries_of = asked # a fork adds its own

def exporter_of(key, on, server, address, port = PORT, collectors = _collectors, flags = [], queries = {}):
    """The exporter that reads a server at `address`, beside it. server: None
    when it is not on the stand. flags: over the collectors. queries: of our
    own, name -> what the exporter's file takes."""
    exporter = service(
        key + "_exporter", on = on, image = "quay.io/prometheuscommunity/postgres-exporter:v0.18.1", ports = [_exporter_port],
        scrape = ":%d/metrics" % _exporter_port, restart = "always", after = [server] if server else [], logs = "logfmt", env = {"DATA_SOURCE_NAME": address},
        cmd = ["--web.listen-address=:%d" % _exporter_port] + collectors + flags + ["--extend.query-path=" + _queries],
        files = {_queries: json.encode(queries)},  # JSON is YAML
    )
    return product(exporter, _exporter_port, protocol = "http", talks = [
        struct(service = server, protocol = "postgres", port = port, label = "metrics", local = True)] if server else []).items

def url(host, port = PORT, database = login.database):
    return "postgresql://%s:%s@%s:%d/%s?sslmode=disable" % (login.user, login.password, host, port, database)

# -- One server --
def server_of(key, on, image, settings, init = "", locale = "C.UTF-8", data = None, flags = [], queries = {}):
    """A server of PostgreSQL's kind: what postgres(...) and its forks stand
    on. settings: a function of the machine, name -> value. init: SQL run once
    beside the default. flags, queries: of its exporter."""
    server = service(
        key, on = on, image = image, ports = [PORT], restart = "always", shm_size_mb = SHM_MB, ulimits = {"nofile": 1048576},
        env = {"POSTGRES_USER": login.user, "POSTGRES_PASSWORD": login.password, "PGDATA": DATA + "/pgdata",
               "POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=" + locale},
        mounts = {DATA: data + "/" + key} if data else {},
        files = lambda m: {CONF: text_of(settings(m)), HBA: hba_text,
                           "/docker-entrypoint-initdb.d/00-stroppy.sql": "CREATE EXTENSION IF NOT EXISTS pg_stat_statements;\n" + init},
        cmd = ["postgres", "-c", "config_file=" + CONF, "-c", "hba_file=" + HBA],
        # Over TCP: the image's temporary server, which runs the init files,
        # answers on the socket only.
        ready = ["pg_isready", "-h", "127.0.0.1", "-U", login.user],
    )
    return struct(service = server, exporter = exporter_of(key, on, server, url("127.0.0.1"), flags = flags, queries = queries))

def postgres(on, key = "postgres", version = "17", settings = {}, clients = 100, data = None, databases = [], queries = 0):
    """on: one machine. data: the disk its files lie on, a path of the
    container without one. clients: the connections it makes room for.
    settings: the test's own, over the ones that fit the machine.
    databases: created beside the default one. queries: analytic ones at
    once, for a load that is not transactions."""
    known(version, settings)
    made = server_of(key, on, "postgres:" + version, lambda m: settings_of(m, version, clients, data, settings, queries), data = data, queries = queries_of(version),
                     init = "".join(["CREATE DATABASE %s;\n" % name for name in databases]))
    return product(made.service, PORT, protocol = "postgres", items = made.exporter, on = on, huge_pages = pages_of(version, clients, data, settings))
