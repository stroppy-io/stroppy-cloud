# PostgreSQL as the database under test: the stand of a topology, the
# client entry, and a server's settings from its machine and the workload.
# The workload sizes the data disk, tunes for its connections and brings
# the runner. Plain Starlark over @test and @stand.
load("@test", "input", "rule", "pick")
load("@stand", "role", "disk", "service", "host", "link")
load("stroppy/std@v0/machines.star", "machines")
load("stroppy/std@v0/haproxy.star", "IDLE_TIMEOUT_S")
load("stroppy/std@v0/host.star", "NOFILE", host_baseline = "baseline")
load("stroppy/std@v0/runs.star", "runs")

versions = ["15", "16", "17", "18"]
exporter_image = "quay.io/prometheuscommunity/postgres-exporter:v0.18.1"
pgbouncer_image = "edoburu/pgbouncer:v1.24.1-p1"
pgbouncer_exporter_image = "quay.io/prometheuscommunity/pgbouncer-exporter:v0.12.1"
haproxy_image = "haproxy:3.0"
etcd_image = "quay.io/coreos/etcd:v3.5.33"

# The superuser and the database every stand is created with, and the
# replication role the replicas connect with. A stand is throwaway: nothing
# here is a secret.
login = struct(user = "postgres", password = "stroppy_postgres", database = "postgres")
replication = struct(user = "replicator", password = "stroppy_replication")

# Paths inside the server containers, and the port of every service.
conf_dir = "/etc/stroppy"
pg_conf = conf_dir + "/postgresql.conf"
pg_hba = conf_dir + "/pg_hba.conf"
pg_init = "/docker-entrypoint-initdb.d/00-stroppy.sql"
patroni_conf = conf_dir + "/patroni.yml"
patroni_init = conf_dir + "/patroni-init.sh"
etcd_conf = conf_dir + "/etcd.yml"
haproxy_path = "/usr/local/etc/haproxy/haproxy.cfg"
pgbouncer_ini = "/etc/pgbouncer/pgbouncer.ini"
pgbouncer_users = "/etc/pgbouncer/userlist.txt"
pg_data = "/var/lib/postgresql/data"

pg_port = 5432
patroni_port = 8008
etcd_client_port = 2379
etcd_peer_port = 2380
proxy_rw = 5000
proxy_ro = 5001
pgbouncer_port = 6432
exporter_port = 9187
pgbouncer_exporter_port = 9127
haproxy_metrics_port = 8405
haproxy_stats_port = 8406

# -- /dev/shm of a server container, in MB. A parallel query shares its hash
# tables and tuple queues through it; Docker's 64 MB ended the power test of
# four streams with "could not resize shared memory segment ... No space left
# on device" (SQLSTATE 53100). A cap, not a reservation: tmpfs holds only what
# the queries share, and what they share is bounded by work_mem.
# --
shm_size = 4096

# The scripts the engine runs; a workload refuses the others.
scripts = ["tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds",
           "simple", "execute_sql", "baseline", "banking"]

# -- Inputs: the topology, as the launch form names them --
version = input.choice("version", versions, default = "17")
replicas = input.int("replicas", min = 0, max = 8, default = 0)
sync_replicas = input.int("sync_replicas", min = 0, max = 8, default = 0)
ha = input.choice("ha", ["none", "patroni"], default = "none")
etcd_nodes = input.choice("etcd_nodes", ["1", "3"], default = "3")
haproxy = input.int("haproxy", min = 0, max = 2, default = 0)
pgbouncer = input.bool("pgbouncer", default = False)
locale = input.string("locale", default = "C.UTF-8")
init_sql = input.string("init_sql", default = "")
tuning = input.choice("tuning", ["auto", "stock"], default = "auto")

# The extensions a launch may create on the benchmark database: bundled
# contrib, or one PGDG package postgresql-<major>-<name> installed when the
# server starts. pg_cron only works preloaded.
# doc: postgresql.org/docs/current/contrib.html; wiki.postgresql.org/wiki/Apt
_extension_packages = {
    "pg_stat_statements": None, "pg_buffercache": None, "pg_prewarm": None, "pg_trgm": None,
    "vector": "pgvector", "pg_partman": "partman", "postgis": "postgis-3", "hypopg": "hypopg", "pg_cron": "cron",
}
_preload_only = ["pg_cron"]
extensions = input.list("extensions", item = input.choice("extension", _extension_packages.keys()),
                        max_items = 9, unique = True, optional = True)
# Every finished WAL segment copied to an archive on the data disk: the
# overhead of continuous archiving, measured.
# doc: postgresql.org/docs/current/continuous-archiving.html
wal_archive = input.bool("wal_archive", default = False)
wal_archive_dir = "/wal_archive"

# The topology rules: synchronous standbys are drawn from the replicas, and
# Patroni needs a replica to fail over to.
_rules = [
    rule("root.sync_replicas <= root.replicas", "sync_le_replicas"),
    rule("root.ha != 'patroni' || root.replicas >= 1", "patroni_needs_replica"),
]

def chosen_extensions(i):
    return getattr(i, "extensions", None) or []

# install_script prepares the container before the server starts: the
# chosen extensions' PGDG packages and the WAL archive owned by postgres;
# empty when there is nothing to prepare.
def install_script(i):
    out = ""
    packages = ["postgresql-$PG_MAJOR-" + _extension_packages[e] for e in chosen_extensions(i) if _extension_packages[e] != None]
    if packages:
        out += ("apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends %s\n" %
                " ".join(packages))
    if getattr(i, "wal_archive", False):
        out += "mkdir -p %s && chown postgres:postgres %s\n" % (wal_archive_dir, wal_archive_dir)
    # set -e: a step that fails stops the container here, before the server
    # starts without an extension the workload asks for.
    return "set -e\n" + out if out else ""

def archive_settings(i):
    if not getattr(i, "wal_archive", False):
        return {}
    return {"archive_mode": "on", "archive_command": "'test ! -f %s/%%f && cp %%p %s/%%f'" % (wal_archive_dir, wal_archive_dir)}

def data_mounts(i, data):
    mounts = {pg_data: data}
    if getattr(i, "wal_archive", False):
        mounts[wal_archive_dir] = "data/wal_archive"
    return mounts

# preload is shared_preload_libraries: pg_stat_statements for the metrics,
# the engine's own library, the chosen extensions that need preloading.
def preload(i, libraries = []):
    libs = ["pg_stat_statements"] + [l for l in libraries if l != "pg_stat_statements"]
    libs += [e for e in chosen_extensions(i) if e in _preload_only and e not in libs]
    return "'" + ",".join(libs) + "'"

def extension_sql(i):
    names = ["pg_stat_statements"] + [e for e in chosen_extensions(i) if e != "pg_stat_statements"]
    return "".join(["CREATE EXTENSION IF NOT EXISTS %s;\n" % e for e in names])

inputs = [version, replicas, sync_replicas, ha, etcd_nodes, haproxy, pgbouncer,
          locale, init_sql, tuning, extensions, wal_archive] + machines.inputs(["db", "db_replica", "etcd", "proxy"], disks = ["db", "db_replica", "etcd"])

# -- Arithmetic of the auto profile (docs/tuning/postgres.md) --
# share is a fraction of a total, rounded down to a step.
def share(total, fraction, step):
    v = int(total * fraction)
    return v - v % step

def _min(a, b):
    return a if a < b else b

def _max(a, b):
    return a if a > b else b

def clamp(v, lo, hi):
    return _max(lo, _min(v, hi))

def ceil_to(v, step):
    # v rounded up to a multiple of step, in whole numbers.
    return -(-v // step) * step

def major(i):
    return int(i.version)

# major_of is the PostgreSQL major an engine runs on when it names none.
def major_of(i):
    return major(i) if hasattr(i, "version") else 17

def ssd(disk_type):
    return "hdd" not in disk_type

# server_settings is the auto profile of one server: memory and I/O from
# its machine, the cluster's counters from the largest database machine and
# the workload, the analytic profile when the workload is a query set.
# doc: postgresql.org/docs/18/runtime-config-resource.html
def server_settings(m, i, workload, disk_type, extra = {}, major = None, libraries = []):
    out = {
        "listen_addresses": "'*'",
        "port": pg_port,
        "timezone": "'UTC'",
        "lc_messages": "'C'",
        "shared_preload_libraries": preload(i, libraries),
    }
    if "pg_cron" in chosen_extensions(i):
        out["cron.database_name"] = "'%s'" % login.database
    out.update(archive_settings(i))
    if i.tuning != "auto":
        # Stock tuning still carries the engine's own block.
        for key in sorted(extra):
            out[key] = extra[key]
        return out

    if major == None:
        major = major_of(i)

    ram = int(m.hardware.ram_gb * 1024)
    cpu = m.hardware.cpu
    data_gb = int(m.disk("data").gb)

    # Memory: a quarter of RAM as shared buffers, three quarters as the
    # planner's cache; a small work_mem for point lookups.
    shared = share(ram, 0.25, 128)
    # An engine with a shared_buffers of its own (OrioleDB) declares it in its
    # settings; work_mem counts from the memory the server really reserves.
    declared = extra.get("shared_buffers")
    if declared != None and declared.endswith("MB"):
        shared = int(declared[:-2])
    maintenance = _min(2048, share(ram, 1.0 / 16, 64))
    out["shared_buffers"] = "%dMB" % shared
    out["effective_cache_size"] = "%dMB" % share(ram, 0.75, 128)
    out["work_mem"] = "16MB"
    out["maintenance_work_mem"] = "%dMB" % maintenance
    out["autovacuum_work_mem"] = "%dMB" % _min(1024, _max(1, maintenance // 2))
    out["huge_pages"] = "try"

    # WAL: checkpoints by the timer, not by volume; every image the stands
    # run is built with lz4.
    if data_gb > 0:
        max_wal = clamp(data_gb * 1024 * 4 // 100, 2048, 32768)
        out["max_wal_size"] = "%dMB" % max_wal
        out["min_wal_size"] = "%dMB" % (max_wal // 4)
    out["checkpoint_timeout"] = 900
    out["checkpoint_completion_target"] = 0.9
    out["wal_compression"] = "lz4"
    if i.replicas > 0:
        out["wal_keep_size"] = "2048MB"

    # The planner and the I/O on SSD-class disks; from 18 one process runs
    # at most 64 I/Os whatever the setting.
    if ssd(disk_type):
        out["random_page_cost"] = 1.1
        depth = 64 if major >= 18 else 200
        out["effective_io_concurrency"] = depth
        out["maintenance_io_concurrency"] = depth

    # The server holds the client's pool (stroppy/std runs.connections: a
    # connection per virtual user or load worker, up to eight per vCPU of the
    # database machine); 20 more for the exporters, Patroni and a psql,
    # rounded up to 50 and never below the upstream 100.
    pool = runs.connections(_max(workload.vus, workload.load_workers), cpu)
    max_connections = _max(100, ceil_to(pool + 20, 50))
    max_workers = _max(8, cpu)
    if workload.analytics:
        # PGTune's data-warehouse profile: half the cores per gather while
        # four queries still run, work_mem over the connections and their
        # workers, three operations each, halved.
        out["jit"] = "on"
        out["max_parallel_workers_per_gather"] = _min((cpu + 1) // 2, _max(4, cpu // 4))
        out["max_parallel_maintenance_workers"] = _min(4, (cpu + 1) // 2)
        out["work_mem"] = "%dMB" % _max(4, (ram - shared) // ((max_connections + cpu) * 3) // 2)
    else:
        # OLTP: JIT and parallel plans only add latency to short queries.
        out["jit"] = "off"
        out["max_parallel_workers_per_gather"] = 0
    out["max_connections"] = max_connections
    out["max_worker_processes"] = max_workers
    out["max_parallel_workers"] = _min(_max(1, cpu), max_workers)

    # Autovacuum: TPC-C's hot tables bloat within minutes.
    out["autovacuum_naptime"] = 10
    out["autovacuum_vacuum_scale_factor"] = 0.05
    out["autovacuum_analyze_scale_factor"] = 0.02
    out["autovacuum_max_workers"] = 5
    out["autovacuum_vacuum_cost_limit"] = 2000
    for key in sorted(extra):
        out[key] = extra[key]
    return out

def conf_text(text_version, settings, extra):
    lines = ["# postgresql.conf for PostgreSQL %s - the package's settings." % text_version]
    for key in sorted(settings):
        lines.append("%s = %s" % (key, settings[key]))
    for key in sorted(extra):
        lines.append("%s = %s" % (key, extra[key]))
    return "\n".join(lines) + "\n"

# huge_pages is how many 2 MB pages the shared memory of a server takes,
# a tenth over for the rest of the segment.
# db_limits are a database container's rlimits: auto tuning opens its file
# limit, stock leaves Docker's.
def db_limits(i):
    return {"nofile": NOFILE} if i.tuning == "auto" else {}

def huge_pages(m, i, workload, extra = {}, segment_mb = 0, major = None):
    if i.tuning != "auto":
        return 0
    settings = server_settings(m, i, workload, "network-ssd", extra, major)
    if settings.get("huge_pages", "try") == "off":
        return 0
    # A tenth over the segment, in 2 MB pages, in whole numbers.
    return ((int(settings["shared_buffers"][:-2]) + segment_mb) * 11 + 19) // 20 + 64

# synchronous_standbys is synchronous_standby_names for n synchronous
# replicas without Patroni: a quorum over the replicas' application names.
def synchronous_standbys(i):
    names = ['"%s-%d"' % ("db_replica", k) for k in range(1, i.replicas + 1)]
    if not hasattr(i, "sync_replicas") or i.sync_replicas <= 0 or len(names) == 0:
        return {}
    return {"synchronous_standby_names": "'ANY %d (%s)'" % (_min(i.sync_replicas, len(names)), ", ".join(names))}

# -- The files of a server --
def hba_conf():
    # Local trust for the image's entrypoint, password auth from the run
    # network, replication for the replicas.
    return ("# pg_hba.conf - the package's rules.\n"
            + "local   all   all                       trust\n"
            + "host    all   all   127.0.0.1/32        trust\n"
            + "host    all   all   ::1/128             trust\n"
            + "host    all   all   0.0.0.0/0           scram-sha-256\n"
            + "host    replication   " + replication.user + "   0.0.0.0/0   scram-sha-256\n")

def init_sql_text(i):
    return ("CREATE ROLE %s WITH REPLICATION LOGIN PASSWORD '%s';\n" % (replication.user, replication.password)
            + extension_sql(i)
            + (i.init_sql.strip() + "\n" if i.init_sql else ""))

def server_args():
    return ["postgres", "-c", "config_file=" + pg_conf, "-c", "hba_file=" + pg_hba]

def ready():
    return ["CMD-SHELL", "pg_isready -h 127.0.0.1 -p %d -U %s" % (pg_port, login.user)]

def server_env(i, locale = None):
    if locale == None:
        locale = i.locale
    return {
        "POSTGRES_USER": login.user,
        "POSTGRES_PASSWORD": login.password,
        "POSTGRES_DB": login.database,
        "PGDATA": pg_data,
        "POSTGRES_HOST_AUTH_METHOD": "scram-sha-256",
        "POSTGRES_INITDB_ARGS": "--data-checksums --locale=" + locale,
    }

# replica_bootstrap clones the primary once, then runs the image's
# entrypoint; -R writes primary_conninfo and standby.signal.
def replica_bootstrap(primary_ip, name, args, install = ""):
    return """set -e
""" + install + """if [ ! -s "$PGDATA/PG_VERSION" ]; then
  mkdir -p "$PGDATA" && chmod 700 "$PGDATA"
  n=0; until PGPASSWORD='%s' pg_basebackup -d 'application_name=%s' -h %s -p %d -U %s -D "$PGDATA" -R -X stream -P; do
    n=$((n+1)); [ $n -ge 60 ] && exit 1; sleep 3; rm -rf "$PGDATA"/*; done
fi
exec docker-entrypoint.sh %s""" % (
        replication.password, name, primary_ip, pg_port, replication.user, " ".join(args))

def exporter_cmd():
    cmd = ["--web.listen-address=:%d" % exporter_port]
    for collector in ["database_wraparound", "long_running_transactions", "postmaster",
                      "process_idle", "stat_activity_autovacuum", "stat_checkpointer",
                      "stat_statements", "stat_wal_receiver", "statio_user_indexes"]:
        cmd.append("--collector." + collector)
    return cmd

def exporter_env():
    return {"DATA_SOURCE_NAME": "postgresql://%s:%s@127.0.0.1:%d/%s?sslmode=disable" % (
        login.user, login.password, pg_port, login.database)}

# pgbouncer_settings is the pooler's auto profile: every virtual user is a
# client connection, two to four server connections per database core.
def pgbouncer_settings(workload, cpu):
    pool = clamp(4 * cpu, 20, 100)
    return {
        "max_client_conn": _max(1000, 4 * workload.vus),
        "default_pool_size": pool,
        "min_pool_size": pool,
        "reserve_pool_size": 5,
        "max_db_connections": pool + 5,
        "max_prepared_statements": 200,
    }

def pgbouncer_conf(i, workload, cpu, host, port):
    settings = pgbouncer_settings(workload, cpu) if i.tuning == "auto" else {}
    return ("; pgbouncer.ini - the package's pool.\n"
            + "[databases]\n"
            + "%s = host=%s port=%d dbname=%s\n" % (login.database, host, port, login.database)
            + "\n[pgbouncer]\n"
            + "listen_addr = *\n"
            + "listen_port = %d\n" % pgbouncer_port
            + "auth_type = scram-sha-256\n"
            + "auth_file = " + pgbouncer_users + "\n"
            + "ignore_startup_parameters = extra_float_digits\n"
            + "pool_mode = transaction\n"
            + "".join(["%s = %s\n" % (key, settings[key]) for key in sorted(settings)]))

def pgbouncer_services(i, workload, where, host, port, after):
    pooler = service(
        "pgbouncer", on = where, image = pgbouncer_image, ports = [pgbouncer_port],
        files = lambda m: {
            pgbouncer_ini: pgbouncer_conf(i, workload, m.hardware.cpu, host, port),
            pgbouncer_users: '"%s" "%s"\n' % (login.user, login.password),
        },
        ready = ["CMD-SHELL", "pg_isready -h 127.0.0.1 -p %d" % pgbouncer_port],
        restart = "always", after = after, ulimits = {"nofile": NOFILE},
    )
    exporter = service(
        "pgbouncer-exporter", on = where, image = pgbouncer_exporter_image, ports = [pgbouncer_exporter_port],
        scrape = "/metrics",
        cmd = ["--pgBouncer.connectionString=postgresql://%s:%s@127.0.0.1:%d/pgbouncer?sslmode=disable" % (
            login.user, login.password, pgbouncer_port)],
        restart = "always", after = [pooler],
    )
    return [pooler, exporter]

# -- The proxy --
# haproxy_conf is the TCP balancer: a listener per access path, checked
# against Patroni's REST API or by a bare connect, idle timeouts as long as
# HAProxy takes, and a metrics listener of HAProxy's own.
def haproxy_conf(listeners, idle_timeout_s, patroni_mode):
    text = ("global\n"
            + "    maxconn 20000\n"
            + "    log /dev/log local0 info\n"
            + "    stats socket /tmp/haproxy.sock mode 660 level admin\n"
            + "    stats socket 127.0.0.1:%d level admin\n" % haproxy_stats_port
            + "defaults\n"
            + "    mode tcp\n"
            + "    retries 2\n"
            + "    timeout connect 4s\n"
            + "    timeout client %ds\n" % idle_timeout_s
            + "    timeout server %ds\n" % idle_timeout_s
            + "    timeout check 5s\n"
            + "    log global\n"
            + "    option tcplog\n")
    for name, port, members, check_port in listeners:
        text += "\nlisten %s\n" % name
        text += "    bind *:%d\n" % port
        text += "    mode tcp\n"
        text += "    balance leastconn\n"
        if patroni_mode:
            text += "    option httpchk\n"
            text += "    http-check send meth GET uri /%s\n" % ("primary" if name == "rw" else "replica")
            text += "    http-check expect status 200\n"
        else:
            text += "    option tcp-check\n"
        text += "    default-server inter 3s fall 3 rise 2 on-marked-down shutdown-sessions\n"
        for service_ref, role in members:
            for inst in service_ref.on(role).instances():
                text += "    server %s %s:%d check port %d weight 100\n" % (inst.machine.name, inst.ip, pg_port, check_port)
    text += ("\nlisten stats\n"
             + "    bind *:8404\n"
             + "    mode http\n"
             + "    stats enable\n"
             + "    stats uri /stats\n"
             + "    stats refresh 5s\n"
             + "\nlisten stroppy_metrics\n"
             + "    bind 127.0.0.1:%d\n" % haproxy_metrics_port
             + "    mode http\n"
             + "    http-request use-service prometheus-exporter if { path /metrics }\n")
    return text

# proxy_members is whose machines a listener's servers are, as (service,
# role) pairs: behind Patroni the REST API says who holds which role, so
# both listeners name every member and keep the ones answering for their
# role — the write path follows the primary, whoever it is. Without Patroni
# the roles are the machines'.
# proxy_ready is the proxy's readiness: its configuration valid, every
# listener with a server that passed its check (read from HAProxy's stats
# socket on loopback), and its own metrics answering. A process that
# listens alone says nothing about a path the workload can take: HAProxy
# takes its servers for up only after their checks pass.
def proxy_ready():
    backends_up = ("exec 3<>/dev/tcp/127.0.0.1/%d && printf 'show stat\\n' >&3 && " % haproxy_stats_port
                   + "cat <&3 | awk -F, '$2==\"BACKEND\" && $18!=\"UP\"{bad=1} END{exit bad}'")
    return ["CMD", "bash", "-ec",
            "haproxy -c -f " + haproxy_path + " && " + backends_up + " && exec 4<>/dev/tcp/127.0.0.1/%d" % haproxy_metrics_port]

def proxy_members(primary, replica, role_of_primary, role_of_replica, patroni_mode):
    writers = [(primary, role_of_primary)]
    readers = [(replica, role_of_replica)]
    if patroni_mode:
        return writers + readers, writers + readers
    return writers, readers

def proxy_services(i, workload, primary, replica, role_of_primary, role_of_replica, proxy, idle_timeout_s, patroni_mode, pooler):
    writers, readers = proxy_members(primary, replica, role_of_primary, role_of_replica, patroni_mode)
    listeners = [("rw", proxy_rw, writers, patroni_port if patroni_mode else pg_port)]
    if i.replicas > 0:
        listeners.append(("ro", proxy_ro, readers, patroni_port if patroni_mode else pg_port))
    ports = sorted([port for _, port, _, _ in listeners])
    after = [primary] + ([replica] if i.replicas > 0 else [])
    out = [service(
        "haproxy", on = proxy, image = haproxy_image, ports = ports,
        files = lambda m: {haproxy_path: haproxy_conf(listeners, idle_timeout_s, patroni_mode)},
        scrape = ":%d/metrics" % haproxy_metrics_port, restart = "always", after = after,
        ready = proxy_ready(),
    )]
    if pooler:
        if pooler:
            out += pgbouncer_services(i, workload, proxy, "127.0.0.1", proxy_rw, after)
    return out

# -- Patroni --
# etcd_conf is the member's file: its peers by address, a fresh cluster
# under the run's token.
def etcd_conf_text(m, i, etcd_service, etcd_role):
    members = ["%s=http://%s:%d" % (inst.machine.name, inst.ip, etcd_peer_port)
               for inst in etcd_service.on(etcd_role).instances()]
    return ("# etcd 3.5 configuration - the package's member.\n"
            + "name: " + m.name + "\n"
            + "data-dir: /var/lib/etcd\n"
            + "listen-peer-urls: http://0.0.0.0:%d\n" % etcd_peer_port
            + "listen-client-urls: http://0.0.0.0:%d\n" % etcd_client_port
            + "initial-advertise-peer-urls: http://%s:%d\n" % (m.ip, etcd_peer_port)
            + "advertise-client-urls: http://%s:%d\n" % (m.ip, etcd_client_port)
            + "initial-cluster: " + ",".join(members) + "\n"
            + "initial-cluster-token: stroppy-etcd\n"
            + "initial-cluster-state: new\n"
            + "heartbeat-interval: 100\n"
            + "election-timeout: 1000\n"
            + "snapshot-count: 100000\n"
            + "quota-backend-bytes: 0\n"
            + "auto-compaction-mode: periodic\n"
            + 'auto-compaction-retention: "1h"\n'
            + "max-request-bytes: 1572864\n"
            + "enable-v2: false\n")

# patroni_conf is a node's file: the DCS by host, the REST API and
# PostgreSQL by the node's address, and the counters a standby must hold at
# least at the primary's value, which Patroni takes from the DCS. The
# bootstrap section is the primary's alone: a node carrying it starts a new
# cluster when it finds none, so on both nodes the one that comes up first
# becomes the leader, away from the listener that writes and from the
# settings the primary's file carries. Without it a node waits for the
# leader and joins it.
def patroni_conf_text(m, i, workload, disk_type, etcd_service, etcd_role, settings, bootstraps):
    hosts = ",".join(["%s:%d" % (inst.ip, etcd_client_port) for inst in etcd_service.on(etcd_role).instances()])
    sync = i.sync_replicas > 0
    bootstrap = ""
    if bootstraps:
        bootstrap = ("bootstrap:\n"
                     # The init script runs once on the new cluster's primary with its
                     # connection string; the file is not executable, sh runs it.
                     + "    post_init: sh " + patroni_init + "\n"
                     # The cluster starts as the plain server does: data
                     # checksums, which pg_rewind needs, and the input's locale.
                     + "    initdb:\n"
                     + "    - data-checksums\n"
                     + "    - locale: " + i.locale + "\n"
                     + "    - encoding: UTF8\n"
                     + "    dcs:\n"
                     + "        ttl: 30\n"
                     + "        loop_wait: 10\n"
                     + "        retry_timeout: 10\n"
                     + "        maximum_lag_on_failover: 1048576\n"
                     + "        synchronous_mode: %s\n" % ("on" if sync else "off")
                     + "        synchronous_mode_strict: %s\n" % ("true" if sync else "false")
                     + "        synchronous_node_count: %d\n" % i.sync_replicas
                     + "        failsafe_mode: false\n"
                     + "        postgresql:\n"
                     # A failed-over old primary rewinds to the new one
                     # instead of cloning it again.
                     + "            use_pg_rewind: true\n"
                     + "            use_slots: true\n")
        if settings:
            bootstrap += "            parameters:\n"
            for key in ["max_connections", "max_worker_processes", "max_locks_per_transaction",
                        "max_wal_senders", "max_replication_slots"] + (["wal_keep_size"] if i.replicas > 0 else []):
                if key in settings:
                    bootstrap += '                %s: "%s"\n' % (key, settings[key])
                elif key == "wal_keep_size":
                    bootstrap += '                wal_keep_size: "2048MB"\n'
                else:
                    bootstrap += '                %s: "%d"\n' % (key, {"max_locks_per_transaction": 64, "max_wal_senders": 10, "max_replication_slots": 10}[key])
    text = ("# patroni.yml - the package's node.\n"
            + "scope: stroppy\n"
            + "namespace: /service\n"
            + "name: " + m.name + "\n"
            + "restapi:\n"
            + "    listen: 0.0.0.0:%d\n" % patroni_port
            + "    connect_address: %s:%d\n" % (m.ip, patroni_port)
            + "etcd3:\n"
            + "    hosts: " + hosts + "\n"
            + bootstrap)
    text += ("postgresql:\n"
             + "    listen: 0.0.0.0:%d\n" % pg_port
             + "    connect_address: %s:%d\n" % (m.ip, pg_port)
             + "    data_dir: " + pg_data + "/pgdata\n"
             + "    bin_dir: /usr/lib/postgresql/" + i.version + "/bin\n"
             # The package's postgresql.conf is the base Patroni writes its
             # own parameters over; the package's pg_hba.conf stays in charge.
             + "    custom_conf: " + pg_conf + "\n"
             + "    parameters:\n"
             + "        hba_file: " + pg_hba + "\n"
             + "    authentication:\n"
             + "        superuser:\n"
             + "            username: " + login.user + "\n"
             + '            password: "%s"\n' % login.password
             + "        replication:\n"
             + "            username: " + replication.user + "\n"
             + '            password: "%s"\n' % replication.password
             + "        rewind:\n"
             + "            username: " + login.user + "\n"
             + '            password: "%s"\n' % login.password
             + "tags:\n"
             + "    nofailover: false\n"
             + "    noloadbalance: false\n"
             + "    clonefrom: false\n"
             + "    nosync: false\n"
             + "watchdog:\n"
             + "    mode: off\n"
             + "    device: /dev/watchdog\n"
             + "    safety_margin: 5\n")
    return text

def patroni_init_sh(i):
    return ("#!/bin/sh\n"
            + "set -eu\n"
            + "psql \"$1\" -v ON_ERROR_STOP=1 <<'STROPPY_SQL'\n"
            + extension_sql(i)
            + (i.init_sql.strip() + "\n" if i.init_sql else "")
            + "STROPPY_SQL\n")

# Our Patroni 4.1.5 images by PostgreSQL major, pinned by digest:
# docker.stroppy.io resolves a name it does not host through Docker Hub,
# GHCR and Quay proxies.
_patroni = {
    "15": "sha256:b11559fa1e03dea5ed9dba5941727ff99c939a2cc2018569efe0b972d0af0c6b",
    "16": "sha256:2d2a50ab1b2d5027f874aee5b1549f5410096546bb165b1b3d7f60e3399637ba",
    "17": "sha256:38091476721967c498b6aed59e530a1ca0771f3206f909cb69ea87b76df6e9db",
    "18": "sha256:8d0cb5df9499fd03035de30e60b41149e037c02fd3f4c8a6be9616089ef71fa2",
}

def patroni_services(i, workload, disk_type, db, db_replica, etcd_service, etcd_role, idle_timeout_s):
    image = "docker.stroppy.io/stroppy-io/patroni:pg" + i.version + "-4.1.5@" + _patroni[i.version]
    ready = ["CMD-SHELL", "curl --fail --silent http://127.0.0.1:%d/health >/dev/null && psql -h 127.0.0.1 -U %s -d %s -c 'SELECT 1'" % (
        patroni_port, login.user, login.database)]

    install = install_script(i)
    start = {"entrypoint": ["bash", "-c", install + 'exec patroni-entrypoint "$@"', "--"], "cmd": [patroni_conf]} if install else {}

    def files(m, is_primary):
        settings = server_settings(m, i, workload, disk_type)
        extra = synchronous_standbys(i) if is_primary else {}
        return {
            pg_conf: conf_text(i.version, settings, extra),
            pg_hba: hba_conf(),
            patroni_conf: patroni_conf_text(m, i, workload, disk_type, etcd_service, etcd_role, settings, is_primary),
            patroni_init: patroni_init_sh(i),
        }

    primary = service(
        "postgres", on = db.first(), image = image, ports = [pg_port, patroni_port],
        scrape = ":%d/metrics" % patroni_port,
        env = {"PGDATA": pg_data + "/pgdata"}, mounts = data_mounts(i, "data/pg"),
        files = lambda m: files(m, True), ready = ready, restart = "always", after = [etcd_service], ulimits = db_limits(i),
        shm_size_mb = shm_size, **start
    )
    out = [primary]
    replica = None
    if i.replicas > 0:
        replica = service(
            "replica", on = db_replica, image = image, ports = [pg_port, patroni_port],
        scrape = ":%d/metrics" % patroni_port,
            env = {"PGDATA": pg_data + "/pgdata"}, mounts = data_mounts(i, "data/pg"),
            files = lambda m: files(m, False), ready = ready, restart = "always", after = [etcd_service], ulimits = db_limits(i),
            shm_size_mb = shm_size, **start
        )
        out.append(replica)
    out.append(service(
        "exporter", on = db, image = exporter_image, ports = [exporter_port], scrape = ":%d/metrics" % exporter_port,
        env = exporter_env(), cmd = exporter_cmd(), restart = "always", after = [primary],
    ))
    if replica != None:
        out.append(service(
            "replica-exporter", on = db_replica, image = exporter_image, ports = [exporter_port],
            scrape = ":%d/metrics" % exporter_port, env = exporter_env(), cmd = exporter_cmd(),
            restart = "always", after = [replica],
        ))
    return out, primary, replica

# -- The stand of the plain topologies: primary, streaming replicas --
# engine is what differs between servers of the PostgreSQL family: the
# image, the environment and the init file of the primary, the exporter's
# command and files, the settings a server adds to the family's profile,
# and the memory its huge-pages segment carries besides shared_buffers.
def postgres_engine(i):
    return struct(
        image = "postgres:" + i.version,
        env = server_env(i),
        init = lambda m: init_sql_text(i),
        exporter_cmd = exporter_cmd(),
        exporter_files = lambda m: {},
        settings = lambda m: {},
        libraries = [],
        segment_mb = lambda m: 0,
        text_version = i.version,
        major = major(i),
    )

def plain_services(i, workload, disk_type, db, db_replica, engine):
    conf = lambda m: conf_text(engine.text_version, server_settings(m, i, workload, disk_type, engine.settings(m), engine.major, engine.libraries), synchronous_standbys(i))
    install = install_script(i)
    # Extensions outside the image are installed before the image's entrypoint runs.
    start = {"entrypoint": ["bash", "-c", install + 'exec docker-entrypoint.sh "$@"', "--"]} if install else {}
    primary = service(
        "postgres", on = db.first(), image = engine.image, ports = [pg_port], env = engine.env,
        mounts = data_mounts(i, "data/pg"),
        files = lambda m: {pg_conf: conf(m), pg_hba: hba_conf(), pg_init: engine.init(m)},
        cmd = server_args(), ready = ready(), restart = "always", ulimits = db_limits(i),
        shm_size_mb = shm_size, **start
    )
    out = [primary]
    replica = None
    if i.replicas > 0:
        replica = service(
            "replica", on = db_replica, image = engine.image, ports = [pg_port], env = engine.env,
            mounts = data_mounts(i, "data/pg"),
            files = lambda m: {pg_conf: conf(m), pg_hba: hba_conf()},
            cmd = lambda m: ["bash", "-c", replica_bootstrap(primary.on(db.first()).ip, m.name, server_args(), install)],
            ready = ready(), restart = "always", after = [primary], ulimits = db_limits(i),
            shm_size_mb = shm_size,
        )
        out.append(replica)
    out.append(service(
        "exporter", on = db, image = exporter_image, ports = [exporter_port], scrape = ":%d/metrics" % exporter_port,
        env = exporter_env(), cmd = engine.exporter_cmd, restart = "always", after = [primary],
        files = lambda m: engine.exporter_files(m),
    ))
    if replica != None:
        out.append(service(
            "replica-exporter", on = db_replica, image = exporter_image, ports = [exporter_port],
            scrape = ":%d/metrics" % exporter_port, env = exporter_env(), cmd = engine.exporter_cmd,
            restart = "always", after = [replica], files = lambda m: engine.exporter_files(m),
        ))
    return out, primary, replica

# stand is what the engine declares for a topology. workload carries the
# data volume in GB (data_gb), the virtual users (vus), whether every step
# is a query set (analytics).
def stand(i, env, workload):
    disk_type = env.disk_classes["ssd"] if "ssd" in env.disk_classes else "network-ssd"
    engine = postgres_engine(i)
    db = role("db", count = 1, size = machines.size(i, "db", "m"), mem = "standard",
              disks = [disk("data", gb = machines.disk_gb(i, "db"), need = workload.data_gb, cls = "ssd", mount = "/data")])
    db_replica = role("db_replica", count = i.replicas, size = machines.size(i, "db_replica", "m"), mem = "standard",
                      disks = [disk("data", gb = machines.disk_gb(i, "db_replica"), need = workload.data_gb, cls = "ssd", mount = "/data")])
    out = [db, db_replica]

    if i.ha == "patroni":
        etcd_role = role("etcd", count = int(i.etcd_nodes), size = machines.size(i, "etcd", "m"), mem = "standard",
                         disks = [disk("data", gb = machines.disk_gb(i, "etcd"), need = 10, cls = "ssd", mount = "/data")])
        etcd_service = service(
            "etcd", on = etcd_role, image = etcd_image, ports = [etcd_client_port, etcd_peer_port],
            cmd = ["/usr/local/bin/etcd", "--config-file=" + etcd_conf],
            mounts = {"/var/lib/etcd": "data/etcd"},
            files = lambda m: {etcd_conf: etcd_conf_text(m, i, etcd_service, etcd_role)},
            scrape = ":%d/metrics" % etcd_client_port, restart = "always",
            ready = ["CMD", "/usr/local/bin/etcdctl", "--endpoints=http://127.0.0.1:%d" % etcd_client_port, "endpoint", "health"],
        )
        services, primary, replica = patroni_services(i, workload, disk_type, db, db_replica, etcd_service, etcd_role, IDLE_TIMEOUT_S)
        out += [etcd_role, etcd_service] + services
        # Without a proxy the pooler sits next to the primary here too: the
        # workload reaches that node, as it would without a pooler.
        if i.pgbouncer and i.haproxy == 0:
            out += pgbouncer_services(i, workload, db, "127.0.0.1", pg_port, [primary])
    else:
        services, primary, replica = plain_services(i, workload, disk_type, db, db_replica, postgres_engine(i))
        out += services
        if i.pgbouncer and i.haproxy == 0:
            out += pgbouncer_services(i, workload, db, "127.0.0.1", pg_port, [primary])

    if i.haproxy > 0:
        proxy = role("proxy", count = i.haproxy, size = machines.size(i, "proxy", "m"), mem = "standard")
        out.append(proxy)
        out += proxy_services(i, workload, primary, replica, db, db_replica, proxy, IDLE_TIMEOUT_S, i.ha == "patroni", i.pgbouncer)

    # Under auto tuning every database machine gets the host profile and
    # huge pages for the whole shared memory segment.
    if i.tuning == "auto":
        out += host_baseline(db, sysctl = lambda m: {"vm.nr_hugepages": huge_pages(m, i, workload, engine.settings(m), engine.segment_mb(m), engine.major)})
        if i.replicas > 0:
            out += host_baseline(db_replica, sysctl = lambda m: {"vm.nr_hugepages": huge_pages(m, i, workload, engine.settings(m), engine.segment_mb(m), engine.major)})
    return out

# -- The client entry --
# url is where the workload connects: the primary, HAProxy's write
# listener in front of a cluster, or PgBouncer in front of either.
def _client_key(i):
    if hasattr(i, "pgbouncer") and i.pgbouncer:
        return "pgbouncer"
    return "haproxy" if i.haproxy > 0 else "postgres"

def client(items, i):
    key = _client_key(i)
    for item in items:
        if type(item) == "service" and item.key == key:
            return item
    fail("missing PostgreSQL client service: " + key)

def url(st, i):
    key = _client_key(i)
    host_addr = getattr(st, key).first().ip
    port = {"pgbouncer": pgbouncer_port, "haproxy": proxy_rw, "postgres": pg_port}[key]
    return "postgresql://%s:%s@%s:%d/%s?sslmode=disable" % (login.user, login.password, host_addr, port, login.database)

# What the Metrics tab of a run watches on a PostgreSQL server: sessions by
# state, the cache hit ratio in percent, rows read and written per second,
# replication lag. Each is a pick of the tab's explorer.
pg_metrics = [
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
]

postgres = struct(
    metrics = pg_metrics,
    versions = versions,
    exporter_image = exporter_image,
    scripts = scripts,
    # The run table's name of the stand: a CEL expression over the run's inputs.
    subject = ("'PostgreSQL ' + inputs.version + (inputs.replicas > 0 ? ' · 1+' + string(inputs.replicas) : '')" +
               " + (inputs.ha == 'patroni' ? ' · patroni' : '') + (inputs.pgbouncer ? ' · pgbouncer' : '')"),
    inputs = inputs,
    stand = stand,
    client = client,
    driver = "pg",
    url = url,
    rules = _rules,
    server_settings = server_settings,
    conf_text = conf_text,
    hba_conf = hba_conf,
    haproxy_path = haproxy_path,
    patroni_conf = patroni_conf,
    pg_conf = pg_conf,
    postgres_engine = postgres_engine,
    plain_services = plain_services,
    huge_pages = huge_pages,
    share = share,
    proxy_services = proxy_services,
    proxy_members = proxy_members,
    haproxy_conf = haproxy_conf,
    proxy_ready = proxy_ready,
)
