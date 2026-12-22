# PostgreSQL: one server, or the machines of a role under Patroni. It knows
# the product: images, ports, readiness, metrics, a configuration that fits
# the machine. How many machines, and whether there is a cluster, it is told.
load("@stand", "link", "process", "service")
load("@test", "input")
load("postgres_names.star", "both", "only_17", "only_18")
load("product.star", "product", "to")

PATRONI = "4.1.5"
PORT = 5432
_rest = 8008
_exporter_port = 9187
_dir = "/etc/stroppy/"
_conf, _hba, _patroni, _init = _dir + "postgresql.conf", _dir + "pg_hba.conf", _dir + "patroni.yml", _dir + "init.sh"
_data = "/var/lib/postgresql/data"

# A stand is throwaway and private to its run: nothing here is a secret.
login = struct(user = "postgres", password = "stroppy_postgres", database = "postgres")
_replication = struct(user = "replicator", password = "stroppy_replication")

# -- What it offers to a form. A field is asked only by the test that lists
# it, and brings its words along. --
fields = struct(version = input.choice("version", ["17", "18"], default = "17", facet = "system"))

# How stroppy speaks to it.
client = struct(driver = "pg", pool = "postgres", options = {})

# Our Patroni 4.1.5 images by PostgreSQL major (deployments/README.md).
_patroni_images = {
    "17": "sha256:38091476721967c498b6aed59e530a1ca0771f3206f909cb69ea87b76df6e9db",
    "18": "sha256:8d0cb5df9499fd03035de30e60b41149e037c02fd3f4c8a6be9616089ef71fa2",
}

# -- The configuration --
def _known(version, settings):
    """Refuses a setting PostgreSQL does not have while the stand is put
    together, before any machine exists. An extension's own (with a dot) is
    the extension's to check."""
    names = both + (only_18 if version == "18" else only_17)
    for name in settings:
        if name not in names and "." not in name:
            fail("PostgreSQL %s has no setting %s" % (version, name))

def _least(a, b):
    return a if a < b else b

def _most(a, b):
    return a if a > b else b

def tuned(m, version, clients, disk = None):
    """What fits the machine (docs/tuning/postgres.md): a quarter of the
    memory as shared buffers, checkpoints by the timer, an SSD's planner
    costs, room for the clients, an autovacuum that keeps up."""
    ram, cpu = int(m.hardware.ram_gb * 1024), int(m.hardware.cpu)
    shared = ram // 4 - ram // 4 % 128
    depth = 64 if version == "18" else 200
    out = {
        "shared_buffers": "%dMB" % shared, "effective_cache_size": "%dMB" % (ram * 3 // 4), "work_mem": "16MB",
        "maintenance_work_mem": "%dMB" % _least(2048, _most(64, ram // 16)), "huge_pages": "try",
        "checkpoint_timeout": 900, "checkpoint_completion_target": 0.9, "wal_compression": "lz4",
        "random_page_cost": 1.1, "effective_io_concurrency": depth, "maintenance_io_concurrency": depth,
        "max_connections": _most(100, clients + 30), "max_worker_processes": _most(8, cpu), "max_parallel_workers": _most(8, cpu),
        "autovacuum_naptime": 10, "autovacuum_vacuum_scale_factor": 0.05, "autovacuum_analyze_scale_factor": 0.02,
        "autovacuum_max_workers": 5, "autovacuum_vacuum_cost_limit": 2000,
    }
    if disk != None:
        wal = _most(2048, _least(32768, int(m.disk(disk).gb) * 1024 * 4 // 100))
        out.update({"max_wal_size": "%dMB" % wal, "min_wal_size": "%dMB" % (wal // 4)})
    return out

def settings_of(m, version, clients, disk, given):
    """The whole configuration: what fits the machine, the test's own over it."""
    out = {"listen_addresses": "'*'", "port": PORT, "timezone": "'UTC'", "lc_messages": "'C'",
           "shared_preload_libraries": "'pg_stat_statements'", "track_io_timing": "on"}
    out.update(tuned(m, version, clients, disk))
    out.update(given)
    return out

def _text(settings):
    return "".join(["%s = %s\n" % (name, settings[name]) for name in sorted(settings)])

_hba_text = "\n".join([
    "local all all trust", "host all all 127.0.0.1/32 trust", "host all all ::1/128 trust", "host all all 0.0.0.0/0 scram-sha-256",
    "host replication %s 0.0.0.0/0 scram-sha-256" % _replication.user, "",
])

def _pages(version, clients, disk, given):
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
_collectors = ["--collector." + name for name in [
    "database_wraparound", "long_running_transactions", "postmaster", "process_idle", "stat_activity_autovacuum", "stat_checkpointer",
    "stat_statements", "stat_wal_receiver", "statio_user_indexes",
]]

def exporter_of(key, on, server, address, port = PORT, collectors = _collectors, extra = None):
    """The exporter beside a server, which reads it at `address`. extra:
    struct(cmd, files) a fork adds."""
    exporter = service(
        key + "_exporter", on = on, image = "quay.io/prometheuscommunity/postgres-exporter:v0.18.1", ports = [_exporter_port],
        scrape = ":%d/metrics" % _exporter_port, restart = "always", after = [server], logs = "logfmt", env = {"DATA_SOURCE_NAME": address},
        cmd = ["--web.listen-address=:%d" % _exporter_port] + collectors + (extra.cmd if extra else []), files = extra.files if extra else {},
    )
    return product(exporter, _exporter_port, protocol = "http", talks = [
        struct(service = server, protocol = "postgres", port = port, label = "metrics", local = True)]).items

def url(host, port = PORT, database = login.database):
    return "postgresql://%s:%s@%s:%d/%s?sslmode=disable" % (login.user, login.password, host, port, database)

# -- One server --
def server_of(key, on, image, settings, init = "", locale = "C.UTF-8", data = None, exporter = None):
    """A server of PostgreSQL's kind: what postgres(...) and its forks stand
    on. settings: a function of the machine, name -> value. init: SQL run once
    beside the default. exporter: struct(cmd, files) over the usual one."""
    server = service(
        key, on = on, image = image, ports = [PORT], restart = "always", shm_size_mb = 4096, ulimits = {"nofile": 1048576},
        env = {"POSTGRES_USER": login.user, "POSTGRES_PASSWORD": login.password, "PGDATA": _data + "/pgdata",
               "POSTGRES_INITDB_ARGS": "--data-checksums --locale=" + locale},
        mounts = {_data: data + "/" + key} if data else {},
        files = lambda m: {_conf: _text(settings(m)), _hba: _hba_text,
                           "/docker-entrypoint-initdb.d/00-stroppy.sql": "CREATE EXTENSION IF NOT EXISTS pg_stat_statements;\n" + init},
        cmd = ["postgres", "-c", "config_file=" + _conf, "-c", "hba_file=" + _hba],
        # Over TCP: the image's temporary server, which runs the init files,
        # answers on the socket only.
        ready = ["pg_isready", "-h", "127.0.0.1", "-U", login.user],
    )
    return struct(service = server, exporter = exporter_of(key, on, server, url("127.0.0.1"), extra = exporter))

def postgres(on, key = "postgres", version = "17", settings = {}, clients = 100, data = None, databases = []):
    """on: one machine. data: the disk its files lie on, a path of the
    container without one. clients: the connections it makes room for.
    settings: the test's own, over the ones that fit the machine.
    databases: created beside the default one."""
    _known(version, settings)
    made = server_of(key, on, "postgres:" + version, lambda m: settings_of(m, version, clients, data, settings), data = data,
                     init = "".join(["CREATE DATABASE %s;\n" % name for name in databases]))
    return product(made.service, PORT, protocol = "postgres", items = made.exporter, on = on, huge_pages = _pages(version, clients, data, settings))

# -- A cluster under Patroni --
def _patroni_text(m, version, dcs, sync, members, settings):
    out = [
        "scope: stroppy", "name: " + m.name,
        "restapi:", "  listen: 0.0.0.0:%d" % _rest, "  connect_address: %s:%d" % (m.ip, _rest),
        "etcd3:", "  hosts: " + ",".join(["%s:%d" % (p.ip, dcs.port) for p in dcs.service.on(dcs.on).instances()]),
    ]
    if [m.name] == members[:1]:
        # One node starts the cluster; the others find it and join.
        out += [
            "bootstrap:", "  post_init: sh " + _init, "  initdb:", "  - data-checksums", "  - locale: C.UTF-8", "  - encoding: UTF8",
            "  dcs:", "    ttl: 30", "    loop_wait: 10", "    retry_timeout: 10", "    maximum_lag_on_failover: 1048576",
            "    synchronous_mode: %s" % ("on" if sync else "off"), "    synchronous_node_count: %d" % _most(1, sync),
            "    postgresql:", "      use_pg_rewind: true", "      use_slots: true", "      parameters:",
        ]
        # What every member must hold alike comes from the cluster.
        for name in ["max_connections", "max_worker_processes"]:
            out.append('        %s: "%s"' % (name, settings[name]))
        out += ['        max_wal_senders: "10"', '        max_replication_slots: "10"', '        max_locks_per_transaction: "64"', '        wal_keep_size: "2048MB"']
    out += [
        "postgresql:", "  listen: 0.0.0.0:%d" % PORT, "  connect_address: %s:%d" % (m.ip, PORT), "  data_dir: %s/pgdata" % _data,
        "  bin_dir: /usr/lib/postgresql/%s/bin" % version, "  custom_conf: " + _conf, "  parameters:", "    hba_file: " + _hba,
        "  authentication:",
        "    superuser:", "      username: " + login.user, '      password: "%s"' % login.password,
        "    replication:", "      username: " + _replication.user, '      password: "%s"' % _replication.password,
        "    rewind:", "      username: " + login.user, '      password: "%s"' % login.password, "",
    ]
    return "\n".join(out)

def patroni(on, etcd, key = "postgres", version = "17", settings = {}, clients = 100, data = None, sync = 0):
    """PostgreSQL on every machine of the role `on`; Patroni elects the
    primary among them through `etcd`. sync: standbys a commit waits for."""
    _known(version, settings)
    if sync >= on.count:
        fail("a commit cannot wait for %d standbys of %d machines" % (sync, on.count))

    def files(m):
        own = settings_of(m, version, clients, data, settings)
        members = [p.machine.name for p in server.on(on).instances()]
        return {_conf: _text(own), _hba: _hba_text, _patroni: _patroni_text(m, version, etcd, sync, members, own),
                _init: "set -eu\npsql \"$1\" -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements'\n"}

    server = service(
        key, on = on, image = "registry.stroppy.io/stroppy-io/patroni:pg%s-%s@%s" % (version, PATRONI, _patroni_images[version]),
        ports = [PORT, _rest], scrape = ":%d/metrics" % _rest, restart = "always", shm_size_mb = 4096, ulimits = {"nofile": 1048576},
        env = {"PGDATA": _data + "/pgdata"}, mounts = {_data: data + "/" + key} if data else {}, files = files, cmd = [_patroni],
        after = [etcd.service],
        ready = ["CMD-SHELL", "curl -fs http://127.0.0.1:%d/health >/dev/null && psql -h 127.0.0.1 -U %s -c 'SELECT 1'" % (_rest, login.user)],
    )
    # Two programs in one container: Patroni starts the server beside it, asks
    # etcd who leads, and answers a proxy that asks the same.
    manager = process("patroni", server, _rest)
    return product(
        server, PORT, protocol = "postgres", on = on, items = exporter_of(key, on, server, url("127.0.0.1")) + [
            link(manager, server, protocol = "postgres", port = PORT, label = "starts and watches", local = True),
            link(manager, etcd.service, protocol = etcd.protocol, port = etcd.port, label = "who is the primary"),
        ], cluster = struct(port = PORT, label = "replication"),
        # Who is the primary changes: a proxy asks each node over HTTP.
        primary = struct(path = "/primary", port = _rest, by = manager), replica = struct(path = "/replica", port = _rest, by = manager),
        huge_pages = _pages(version, clients, data, settings),
    )
