# OrioleDB: PostgreSQL with the OrioleDB storage engine, from the upstream
# image. The server, its replicas, HAProxy and the client entry are the
# PostgreSQL family's (stroppy/postgres); the storage engine's settings, its
# exporter's queries and the initdb locale are this engine's.
load("@test", "input")
load("@stand", "role", "disk", "service", "host")
load("stroppy/std@v0/machines.star", "buffer_too_large", "machines")
load("stroppy/std@v0/haproxy.star", "IDLE_TIMEOUT_S")
load("stroppy/std@v0/host.star", host_baseline = "baseline")
load("stroppy/postgres@v0/postgres.star",
     "plain_services", "proxy_services", "server_settings", "share", "clamp", "ceil_to",
     "huge_pages", "server_env", "ready", "server_args", "exporter_cmd", "replica_bootstrap",
     "pg_conf", "pg_hba", "pg_init", "pg_data", "pg_port", "proxy_rw", "exporter_port", "exporter_image",
     "login", "replication", "scripts", "client", "url", "pg_metrics")

# doc: hub.docker.com/r/orioledb/orioledb — the release and main images by tag
# disk_need is what the engine takes on its data disk for a data volume:
# its page files and undo logs, which it cleans up behind the workload
# rather than ahead of it. Measured on the TPC-DS benchmark at SF1: the
# volume the other engines take (5 GB, an 8 GB disk) filled the disk at
# 85 % of the run, the same run finished on a 32 GB disk.
orioledb_disk_factor = 4

def disk_need(data_gb):
    return data_gb * orioledb_disk_factor

image_tags = ["latest-pg18", "latest-pg17", "latest-pg16",
              "beta19-pg18", "beta19-pg17", "beta19-pg16",
              "beta18-pg18", "beta18-pg17", "beta18-pg16",
              "beta17-pg18", "beta17-pg17", "beta17-pg16"]

# The exporter's queries of the engine's page pools and undo logs.
# doc: orioledb.com/docs/usage/configuration — orioledb_page_stats, orioledb_undo_size
queries_path = "/etc/stroppy/orioledb-queries.yaml"
queries = """orioledb_pages:
  query: "SELECT pool_name, busy_pages, free_pages, dirty_pages, all_pages FROM orioledb_page_stats()"
  master: true
  metrics:
    - pool_name:
        usage: "LABEL"
        description: "OrioleDB page pool"
    - busy_pages:
        usage: "GAUGE"
        description: "Pages in use"
    - free_pages:
        usage: "GAUGE"
        description: "Free pages"
    - dirty_pages:
        usage: "GAUGE"
        description: "Dirty pages not yet written"
    - all_pages:
        usage: "GAUGE"
        description: "Pages in the pool"
orioledb_undo:
  query: "SELECT undo_type, undo_size FROM orioledb_undo_size()"
  master: true
  metrics:
    - undo_type:
        usage: "LABEL"
        description: "Undo log kind"
    - undo_size:
        usage: "GAUGE"
        description: "Undo log size, bytes"
"""

# -- Inputs: the old launch form's names --
image_tag = input.choice("image_tag", image_tags, default = "beta19-pg17")
replicas = input.int("replicas", min = 0, max = 8, default = 0)
haproxy = input.int("haproxy", min = 0, max = 2, default = 0)
main_buffers_mb = input.int("main_buffers_mb", min = 0, max = 4194304, default = 0)
initdb_locale = input.string("initdb_locale", default = "C.UTF-8")
# The -ubuntu flavour of a tag (glibc locales) instead of the Alpine one.
ubuntu_base = input.bool("ubuntu_base", default = False)
oriole_by_default = input.bool("default_table_access_method", default = True)
init_sql = input.string("init_sql", default = "")
tuning = input.choice("tuning", ["auto", "stock"], default = "auto")

inputs = [image_tag, ubuntu_base, replicas, haproxy, main_buffers_mb, initdb_locale, oriole_by_default, init_sql, tuning] + \
    machines.inputs(["db", "db_replica", "proxy"], disks = ["db", "db_replica"])

def _max(a, b):
    return a if a > b else b

def _min(a, b):
    return a if a < b else b

# pg_major is the PostgreSQL major of an image tag: beta19-pg17 is 17.
def pg_major(tag):
    return int(tag[tag.rfind("-pg") + 3:])

# engine_env is the server's environment under this engine's initdb locale.
def engine_env(i):
    return server_env(i, i.initdb_locale)

# init_sql_text runs once on the primary's first start: the replication
# role, the extensions, and OrioleDB as the default table access method.
def init_sql_text(i):
    text = ("CREATE ROLE %s WITH REPLICATION LOGIN PASSWORD '%s';\n" % (replication.user, replication.password)
            + "CREATE EXTENSION IF NOT EXISTS pg_stat_statements;\n")
    if i.default_table_access_method:
        text += "CREATE EXTENSION IF NOT EXISTS orioledb;\nALTER SYSTEM SET default_table_access_method = 'orioledb';\n"
    if i.init_sql:
        text += i.init_sql.strip() + "\n"
    return text

def exporter_cmd_of_engine():
    cmd = exporter_cmd()
    cmd.append("--no-collector.stat_user_tables")
    cmd.append("--extend.query-path=" + queries_path)
    return cmd

# oriole_settings is what a server of this engine sets on top of the
# family's profile (docs/tuning/orioledb.md): the engine's block in the
# conf, the page cache sized by whether OrioleDB is the default engine,
# twice the worker slots, and the recovery pools of a standby.
# doc: orioledb.com/docs/usage/configuration — Memory configuration
def oriole_settings(m, i, workload):
    oriole_only = i.default_table_access_method
    out = {
        "orioledb.free_tree_buffers": "8MB",
        "orioledb.catalog_buffers": "8MB",
        "orioledb.max_io_concurrency": 0,
        "orioledb.default_compress": -1,
        "orioledb.serializable": "'table_lock'",
        "orioledb.use_mmap": "off",
        "orioledb.device_length": "0MB",
        "orioledb.enable_rewind": "off",
        "orioledb.enable_stopevents": "off",
        "orioledb.debug_disable_bgwriter": "off",
        "orioledb.recovery_pool_size": 3,
        "orioledb.recovery_idx_pool_size": 3,
        "orioledb.recovery_queue_size": "8MB",
    }
    if i.tuning != "auto":
        return out

    ram = int(m.hardware.ram_gb * 1024)
    cpu = m.hardware.cpu
    # OrioleDB keeps JIT off: on beta19-pg17 a long query ended its backend
    # inside LLVM with memory to spare.
    out["jit"] = "off"

    # The page cache of OrioleDB tables: 256 MB is the guide's start when
    # OrioleDB is the only engine; with heap tables in play a quarter of RAM
    # at most, an eighth of RAM otherwise; a fixed size wins.
    if i.main_buffers_mb > 0:
        main = i.main_buffers_mb
    elif oriole_only:
        main = share(ram, 0.30, 128)
    else:
        main = share(ram, 0.125, 128)
    shared = 256 if oriole_only else share(ram, 0.125, 128)
    max_workers = _max(8, 2 * cpu)
    max_connections = _max(100, ceil_to(workload.vus + 20, 50))
    out["shared_buffers"] = "%dMB" % shared
    out["max_worker_processes"] = max_workers
    out["max_parallel_workers"] = _min(_max(1, cpu), max_workers)

    # The undo ring: a floor of 16 blocks of 8 kB per process slot, a tenth
    # over; otherwise a sixteenth of the page cache, at most 1 GB.
    procs = max_connections + max_workers + 10 + 5 + 10
    undo_floor = (procs * 11 + 79) // 80
    out["orioledb.main_buffers"] = "%dMB" % main
    out["orioledb.undo_buffers"] = "%dMB" % _max(undo_floor, _min(1024, main // 16))
    out["orioledb.xid_buffers"] = "8MB"
    out["orioledb.temp_buffers"] = "8MB"
    out["orioledb.bgwriter_num_workers"] = clamp(cpu // 4, 1, 4)
    if oriole_only:
        out["orioledb.checkpoint_completion_ratio"] = 1.0
    if m.role == "db_replica":
        # A standby replays WAL all the time: most of the cores for the
        # recovery pools, mostly for rows.
        total = _max(2, cpu * 3 // 4)
        pool = -(-total * 2 // 3)
        out["orioledb.recovery_pool_size"] = pool
        out["orioledb.recovery_idx_pool_size"] = _max(1, total - pool)
        out["orioledb.recovery_queue_size"] = "32MB"
    return out

def orioledb_engine(i, workload):
    settings = lambda m: oriole_settings(m, i, workload)
    return struct(
        image = "orioledb/orioledb:" + i.image_tag + ("-ubuntu" if i.ubuntu_base else ""),
        env = engine_env(i),
        init = lambda m: init_sql_text(i),
        exporter_cmd = exporter_cmd_of_engine(),
        exporter_files = lambda m: {queries_path: queries},
        settings = settings,
        libraries = ["orioledb"],
        segment_mb = lambda m: int(settings(m)["orioledb.main_buffers"][:-2]) + int(settings(m)["orioledb.undo_buffers"][:-2]),
        text_version = str(pg_major(i.image_tag)),
        major = pg_major(i.image_tag),
    )

# stand is what the engine declares: the family's server and replicas under
# this engine, HAProxy in front of a cluster. workload is the family's.
def stand(i, env, workload):
    disk_type = env.disk_classes["ssd"] if "ssd" in env.disk_classes else "network-ssd"
    engine = orioledb_engine(i, workload)
    db = role("db", count = 1, size = machines.size(i, "db", "m"), mem = "standard",
              disks = [disk("data", gb = machines.disk_gb(i, "db"), need = disk_need(workload.data_gb), cls = "ssd", mount = "/data")])
    db_replica = role("db_replica", count = i.replicas, size = machines.size(i, "db_replica", "m"), mem = "standard",
                      disks = [disk("data", gb = machines.disk_gb(i, "db_replica"), need = disk_need(workload.data_gb), cls = "ssd", mount = "/data")])
    services, primary, replica = plain_services(i, workload, disk_type, db, db_replica, engine)
    out = [db, db_replica] + services
    if i.haproxy > 0:
        proxy = role("proxy", count = i.haproxy, size = machines.size(i, "proxy", "m"), mem = "standard")
        out += [proxy] + proxy_services(i, workload, primary, replica, db, db_replica, proxy, IDLE_TIMEOUT_S, False, False)
    if i.tuning == "auto":
        out += host_baseline(db, sysctl = lambda m: {"vm.nr_hugepages": huge_pages(m, i, workload, engine.settings(m), engine.segment_mb(m), engine.major)})
        if i.replicas > 0:
            out += host_baseline(db_replica, sysctl = lambda m: {"vm.nr_hugepages": huge_pages(m, i, workload, engine.settings(m), engine.segment_mb(m), engine.major)})
    return out

# A fixed main buffer must fit every database machine.
def _can_start(i, st, facts):
    if i.main_buffers_mb > 0:
        machines.check_buffer(st, ["db", "db_replica"], i.main_buffers_mb)

orioledb = struct(
    can_start = _can_start,
    refusals = [buffer_too_large],
    # Scripts stroppy cannot run on OrioleDB yet, by the issue that tracks them.
    broken = {"banking": 312},
    metrics = pg_metrics,
    image_tags = image_tags,
    exporter_image = exporter_image,
    queries_path = queries_path,
    scripts = scripts,
    # The run table's name of the stand: a CEL expression over the run's inputs.
    subject = "'OrioleDB ' + inputs.image_tag + (inputs.replicas > 0 ? ' · 1+' + string(inputs.replicas) : '')",
    inputs = inputs,
    stand = stand,
    client = client,
    driver = "pg",
    url = url,
    oriole_settings = oriole_settings,
)
