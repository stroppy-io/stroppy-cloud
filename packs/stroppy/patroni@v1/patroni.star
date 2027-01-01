# Patroni: PostgreSQL, or a fork of it, on every machine of a role, one of
# them the primary.
load("@stand", "link", "process", "service")
load("@test", "pick")
load("stroppy/postgres@v1", "CONF", "DATA", "HBA", "PORT", "SHM_MB", "exporter_of", "hba_text", "known", "login", "pages_of", "queries_of", "replication", "settings_of",
     "text_of", postgres_client = "client", postgres_fields = "fields", postgres_metrics = "metrics", postgres_url = "url")
load("stroppy/std@v1", "product")

VERSION = "4.1.5"
_rest = 8008
_patroni, _init, _start = "/etc/stroppy/patroni.yml", "/etc/stroppy/init.sh", "/etc/stroppy/start.sh"
_wal = "/var/lib/postgresql/wal"
# The image gives the server its data directory only.
_start_text = "set -eu\nchown postgres:postgres %s\nexec patroni-entrypoint %s\n" % (_wal, _patroni)
fields, client, url = postgres_fields, postgres_client, postgres_url
metrics = postgres_metrics + [
    pick("patroni_primary", expr = "sum by (name) (patroni_primary)"),
    pick("patroni_behind", expr = "scalar(max(patroni_xlog_location)) - max by (name) (patroni_xlog_replayed_location > 0)"),
    pick("patroni_streaming", expr = "count(patroni_postgres_streaming == 1)"),
    pick("patroni_etcd", expr = "time() - min by (name) (patroni_dcs_last_seen)"),
]

# Our Patroni 4.1.5 images by PostgreSQL major (deployments/README.md).
_patroni_images = {
    "15": "sha256:b11559fa1e03dea5ed9dba5941727ff99c939a2cc2018569efe0b972d0af0c6b",
    "16": "sha256:2d2a50ab1b2d5027f874aee5b1549f5410096546bb165b1b3d7f60e3399637ba",
    "17": "sha256:38091476721967c498b6aed59e530a1ca0771f3206f909cb69ea87b76df6e9db",
    "18": "sha256:8d0cb5df9499fd03035de30e60b41149e037c02fd3f4c8a6be9616089ef71fa2",
}

def _postgres(version, clients, data, wal, settings, queries):
    """The server Patroni runs when the test names no other."""
    known(version, settings)
    return struct(
        settings = lambda m: settings_of(m, version, clients, data, settings, queries, wal), locale = "C.UTF-8", init = "", flags = [], queries = queries_of(version),
        huge_pages = pages_of(version, clients, data, settings), bin_dir = "/usr/lib/postgresql/%s/bin" % version, rewind = True,
        image = "registry.stroppy.io/stroppy-io/patroni:pg%s-%s@%s" % (version, VERSION, _patroni_images[version]),
    )

def _patroni_text(m, engine, dcs, sync, members, settings, wal):
    waldir = ["  - waldir: %s/pg_wal" % _wal] if wal else []
    out = [
        "scope: stroppy", "name: " + m.name,
        "restapi:", "  listen: 0.0.0.0:%d" % _rest, "  connect_address: %s:%d" % (m.ip, _rest),
        "etcd3:", "  hosts: " + ",".join(["%s:%d" % (p.ip, dcs.port) for p in dcs.service.on(dcs.on).instances()]),
    ]
    if [m.name] == members[:1]:
        # One node starts the cluster; the others find it and join.
        out += [
            "bootstrap:", "  post_init: sh " + _init, "  initdb:", "  - data-checksums", "  - locale: " + engine.locale, "  - encoding: UTF8"] + waldir + [
            "  dcs:", "    ttl: 30", "    loop_wait: 10", "    retry_timeout: 10", "    maximum_lag_on_failover: 1048576",
            # Whichever standbys answer first, as the majority of other engines.
            "    synchronous_mode: %s" % ("quorum" if sync else "off"), "    synchronous_node_count: %d" % (sync or 1),
            "    postgresql:", "      use_pg_rewind: %s" % ("true" if engine.rewind else "false"), "      use_slots: true", "      parameters:",
        ]
        # What every member must hold alike comes from the cluster.
        for name in ["max_connections", "max_worker_processes"]:
            out.append('        %s: "%s"' % (name, settings[name]))
        out += ['        max_wal_senders: "10"', '        max_replication_slots: "10"', '        max_locks_per_transaction: "64"', '        wal_keep_size: "2048MB"']
    out += [
        "postgresql:", "  listen: 0.0.0.0:%d" % PORT, "  connect_address: %s:%d" % (m.ip, PORT), "  data_dir: %s/pgdata" % DATA,
        "  bin_dir: " + engine.bin_dir,
        # A copy begins with a checkpoint. Left alone it is spread over minutes, as
        # the server's own ones are, and the standbys wait for it.
        "  basebackup:", "  - checkpoint: fast"] + waldir + [
        "  custom_conf: " + CONF, "  parameters:", "    hba_file: " + HBA,
        "  authentication:",
        "    superuser:", "      username: " + login.user, '      password: "%s"' % login.password,
        "    replication:", "      username: " + replication.user, '      password: "%s"' % replication.password,
        "    rewind:", "      username: " + login.user, '      password: "%s"' % login.password, "",
    ]
    return "\n".join(out)

# Less journal than a heavy load writes in a second, and how long a standby may
# take to read what a load of terabytes left it.
_level_bytes, _patience = 268435456, "3 hours"

def caught_up(on):
    """What to ask the primary after a load and before a measurement, for
    execute_once: it answers once every standby of the role `on` holds what the
    primary does. A load outruns the standbys by hundreds of gigabytes, and one
    that still reads them takes the disk and the commits of the measurement."""
    return {"standbys": """DO $$
DECLARE
  began timestamptz DEFAULT clock_timestamp();
BEGIN
  WHILE (SELECT count(*) FROM pg_stat_replication
         WHERE state = 'streaming' AND pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn) < %d) < %d LOOP
    IF EXISTS (SELECT FROM pg_replication_slots WHERE wal_status = 'lost') THEN
      RAISE EXCEPTION 'a standby fell so far behind the load that the primary no longer has the journal it needs';
    END IF;
    IF clock_timestamp() > began + interval '%s' THEN
      RAISE EXCEPTION 'the standbys are still behind the load after %s';
    END IF;
    PERFORM pg_sleep(5);
  END LOOP;
END $$""" % (_level_bytes, on.count - 1, _patience, _patience)}

def patroni(on, etcd, key = "postgres", version = "17", settings = {}, clients = 100, data = None, wal = None, sync = 0, queries = 0, engine = None, databases = []):
    """PostgreSQL on every machine of the role `on`; Patroni elects the
    primary among them through `etcd`. data, wal: the disks its files and its
    journal lie on; without wal the journal lies among the files. sync:
    standbys a commit waits for. queries: analytic ones at once, for a load that is not transactions.
    engine: a fork's server (orioledb's engine(...)), which has its own version,
    settings, clients and queries. databases: created beside the default one."""
    engine = engine or _postgres(version, clients, data, wal, settings, queries)
    if sync >= on.count:
        fail("a commit cannot wait for %d standbys of %d machines" % (sync, on.count))

    def files(m):
        own = engine.settings(m)
        members = [p.machine.name for p in server.on(on).instances()]
        return {CONF: text_of(own), HBA: hba_text, _patroni: _patroni_text(m, engine, etcd, sync, members, own, wal),
                _init: "set -eu\npsql \"$1\" -v ON_ERROR_STOP=1 <<'SQL'\nCREATE EXTENSION IF NOT EXISTS pg_stat_statements;\n%sSQL\n" % (engine.init + "".join(["CREATE DATABASE %s;\n" % name for name in databases]))} | ({_start: _start_text} if wal else {})

    server = service(
        key, on = on, image = engine.image,
        ports = [PORT, _rest], scrape = ":%d/metrics" % _rest, restart = "always", shm_size_mb = SHM_MB, ulimits = {"nofile": 1048576},
        env = {"PGDATA": DATA + "/pgdata"}, mounts = ({DATA: data + "/" + key} if data else {}) | ({_wal: wal + "/" + key} if wal else {}), files = files,
        entrypoint = ["sh", _start] if wal else [], cmd = [] if wal else [_patroni],
        after = [etcd.service],
        ready = ["CMD-SHELL", "curl -fs http://127.0.0.1:%d/health >/dev/null && psql -h 127.0.0.1 -U %s -c 'SELECT 1'" % (_rest, login.user)],
    )
    # Two programs in one container: Patroni starts the server beside it, asks
    # etcd who leads, and answers a proxy that asks the same.
    manager = process("patroni", server, _rest)
    return product(
        server, PORT, protocol = "postgres", on = on, items = exporter_of(key, on, server, url("127.0.0.1"), flags = engine.flags, queries = engine.queries) + [
            link(manager, server, protocol = "postgres", port = PORT, label = "starts and watches", local = True),
            link(manager, etcd.service, protocol = etcd.protocol, port = etcd.port, label = "who is the primary"),
        ], cluster = struct(port = PORT, label = "replication"),
        # Who is the primary changes: a proxy asks each node over HTTP.
        primary = struct(path = "/primary", port = _rest, by = manager), replica = struct(path = "/replica", port = _rest, by = manager),
        huge_pages = engine.huge_pages,
    )
