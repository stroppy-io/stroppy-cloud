# The Greenplum family: one coordinator and primary segments over the hosts of
# a role, and, when it is given a standby, a mirror of every segment and a
# second coordinator (docs/tuning/mpp.md).
load("@stand", "host", "link", "service")
load("@test", "input", "pick", "seconds")
load("mpp_queries.star", "exporter_flags", "queries_of", "settings_of")
load("mpp_scripts.star", "cluster_script", "init_script", "watcher")
load("stroppy/postgres@v1", "PORT", "exporter_of", postgres_client = "client")
load("stroppy/std@v1", "product")

_data, _conf, _port_base, _mirror_base, _ssh_port = "/data/mpp", "/etc/stroppy/", 6000, 7000, 2222
# legacy: the forks of Greenplum 6, on PostgreSQL 9.4.
# share: how much of a segment's memory limit a query is promised, in percent;
# 75 where not said. WarehousePG 7.6.1 goes past the promise by a third and
# more: with 75 its q17 of TPC-H at SF 1000 ran into the limit and failed.
ENGINES = {
    "greenplum": struct(name = "Greenplum", versions = {
        "7.1.0": struct(image = "greenplum:7.1.0@sha256:3dc3788f52cdad0e3b382719e4621d068bc9010cc5bc2a96d0b2eef4c47fa76a", legacy = False),
        "6.27.1": struct(image = "greenplum:6.27.1@sha256:98900f6dc33ac483bb89119f52670b689e84a72181f61d9f194ea9852894f6ca", legacy = True),
    }),
    "greengage": struct(name = "Greengage", versions = {
        "7.5.1": struct(image = "greengage:7.5.1@sha256:4b43daf101b75a0f1ede061f78a2b1f7686a002afdc038c33c4bff2ab4e48797", legacy = False),
        "8.0.0-alpha.1": struct(image = "greengage:8.0.0-alpha.1@sha256:55b3cc80feab911ec90304e6ec0d1030a7d756bd63c64433bcfe828e89c80071", legacy = False),
        "6.32.0": struct(image = "greengage:6.32.0@sha256:8825741d9d5bac20f774b3c341bd5cf8bf8975c9dbdd973d762b8a516c20ac49", legacy = True),
    }),
    "warehousepg": struct(name = "WarehousePG", versions = {
        "7.6.1": struct(image = "warehousepg:7.6.1-whpg@sha256:b2422dbd9dd63a75afa005befb2790191e1159bb81aa0c9d7636c28175b52329", legacy = False, share = 50),
        "6.27.7": struct(image = "warehousepg:6.27.7-whpg@sha256:369f735049b56e583a95673301f1461dfe82c823ddc40408443b9c5ec08c0017", legacy = True),
    }),
    "opengpdb": struct(name = "OpenGPDB", versions = {
        "6.30.2": struct(image = "opengpdb:6.30.2@sha256:4be443c8967d1896e61e5fa35428faccc631bb9801fe30b2c527d1dc07d1931c", legacy = True),
    }),
    "cloudberry": struct(name = "Cloudberry", versions = {
        "2.1.0": struct(image = "cloudberry:2.1.0-incubating@sha256:31b1c6ba0b571667d05c6abfda3d3959e22f5ebdb232602110b8d49d05b519c1", legacy = False),
    }),
}

def fields_of(engine):
    """The inputs of one database of the family, a name of ENGINES."""
    return struct(version = input.choice("version", ENGINES[engine].versions.keys(), facet = "system"))

metrics = [
    pick("mpp_down", expr = "sum(1 - gp_segment_up)"),
    pick("mpp_rows", expr = "sum by (gp_segment_id) (rate(gp_segment_db_tup_returned[1m]))"),
    pick("mpp_commits", expr = "sum by (gp_segment_id) (rate(gp_segment_db_xact_commit[1m]))"),
    pick("mpp_reads", expr = "sum by (gp_segment_id) (rate(gp_segment_db_blks_read[1m]))"),
    pick("mpp_spill", expr = "sum by (gp_segment_id) (rate(gp_segment_db_temp_bytes[1m]))"),
    pick("mpp_queue", expr = " or ".join([
         'label_replace(sum(gp_queue_running{rsqname="pg_default"}), "statements", "running", "", "")',
         'label_replace(sum(gp_queue_waiting{rsqname="pg_default"}), "statements", "waiting", "", "")'])),
    pick("mpp_locks", expr = 'max by (mode) (pg_locks_count{datname="stroppy"}) > 0'),
    # Packets the interconnect lost: it is UDP, a full socket drops them.
    pick("mpp_interconnect", expr = 'sum by ("graphene.agent") (rate(node_netstat_Udp_RcvbufErrors[1m]) + rate(node_netstat_Udp_InErrors[1m]))'),
]
mirror_metrics = [pick("mpp_mirror_lag", expr = "max by (gp_segment_id) (gp_mirror_replay_lag_bytes)")]

client = postgres_client
# What stroppy calls its schema of the analytic loads: tables spread over the segments.
DIALECT = "gp"

def client_of(engine, version):
    """How the loads of transactions speak to it. The forks on 9.4 cannot drop
    a function by its name alone, and a new stand has nothing to drop."""
    if not ENGINES[engine].versions[version].legacy:
        return client
    return struct(driver = client.driver, pool = client.pool, options = client.options, keeps = ["drop_schema"])

def url(host, port = PORT):
    return "postgresql://stroppy:stroppy@%s:%d/stroppy?sslmode=disable" % (host, port)

def _least(a, b):
    return a if a < b else b

def _most(a, b):
    return a if a > b else b

def _buffers(m, instances, queries):
    """MB of shared buffers of one instance. Analytic queries read past them;
    transactions live in heap tables and indexes: a quarter of the machine."""
    return 125 if queries else int(m.hardware.ram_gb * 1024) // 4 // instances

def _vmem(m, instances, queries):
    """MB of memory one instance on this machine may take."""
    ram = int(m.hardware.ram_gb * 1024)
    shared = 0 if queries else _buffers(m, instances, queries) * instances
    return (ram - (3072 if ram > 32768 else 2048) - shared) * 9 // 10 // instances

def _gucs(m, instances, disk, statement, connections, queries, mirrored, legacy, given):
    """instances: those the memory of the machine is shared by."""
    ram, gb, vmem = int(m.hardware.ram_gb * 1024), int(m.disk(disk).gb), _vmem(m, instances, queries)
    out = {
        "gp_vmem_protect_limit": vmem, "max_statement_mem": "%dMB" % (vmem * 9 // 10), "statement_mem": "%dMB" % statement,
        "work_mem": "%dMB" % _least(1024, _most(32, ram // 10 // instances)), "effective_cache_size": "%dMB" % (ram // 2 // instances),
        "runaway_detector_activation_percent": 100, "gp_resource_manager": "queue", "optimizer": "on" if queries else "off", "gp_autostats_mode": "none",
        "gp_max_packet_size": 1420, "gp_interconnect_queue_depth": 16, "gp_interconnect_snd_queue_depth": 16,
        # Every transaction over the segments is prepared: as many as there are sessions.
        "max_prepared_transactions": connections, "max_connections": connections,
        # gpinitsystem writes "all": every statement of the load would go to the log.
        "log_statement": "none", "track_io_timing": "on", "stats_queue_level": "on",
    }
    if mirrored:
        # A dead primary gives way to its mirror within minutes, a slow one is
        # left alone; the log kept for a dead mirror may not fill the disk.
        out.update(gp_fts_probe_timeout = 120, gp_fts_probe_interval = 60, gp_segment_connect_timeout = 600,
                   max_slot_wal_keep_size = "%dMB" % _most(1024, gb * 1024 // 10 // instances))
    else:
        out.update(gp_fts_probe_timeout = 600, gp_fts_probe_interval = 600, gp_segment_connect_timeout = 1800)
    if not legacy:
        out["max_wal_size"] = "%dMB" % _least(16384, _most(4096, gb * 1024 // 10 // instances))
    if queries:
        if not legacy:
            out["autovacuum"] = "off"
    else:
        # Without the detector an UPDATE locks its whole table.
        out.update(gp_enable_global_deadlock_detector = "on", gp_global_deadlock_detector_period = "10s", random_page_cost = 1.1,
                   shared_buffers = "%dMB" % _buffers(m, instances, queries))
    out.update(given)
    return "".join(["%s = %s\n" % (name, out[name]) for name in out])

def _kernel(m, instances, queries):
    ram = int(m.hardware.ram_gb * 1024)
    small = ram <= 65536
    return {
        "vm.swappiness": 1, "vm.overcommit_memory": 2,
        "vm.overcommit_ratio": _least(100, _most(50, 100 - 100 * 26 * instances * _vmem(m, instances, queries) // 1000 // ram)),
        "vm.dirty_ratio": 10 if small else _most(1, 409600 // ram), "vm.dirty_background_ratio": 3 if small else _most(1, 153600 // ram),
        "vm.max_map_count": 262144, "vm.nr_hugepages": 0, "vm.min_free_kbytes": ram * 1024 * 3 // 100, "kernel.sem": "250 32000 100 128",
        "fs.file-max": 2097152, "fs.aio-max-nr": 1048576, "net.core.somaxconn": 4096, "net.core.rmem_max": 16777216, "net.core.wmem_max": 16777216,
        # Under the interconnect's flood a machine of the cloud loses its TCP for
        # up to eight minutes, while the query goes on over UDP. A connection is
        # asked every 30 seconds and given up after twenty minutes, a new one is
        # tried for as long as gp_segment_connect_timeout lets it.
        "net.ipv4.tcp_keepalive_time": 60, "net.ipv4.tcp_keepalive_intvl": 30, "net.ipv4.tcp_keepalive_probes": 40, "net.ipv4.tcp_syn_retries": 9,
    }

def mpp(coordinator, segments, engine, version, standby = None, key = "mpp", data = "data", per_host = 0, clients = 100, queries = 0, settings = {}):
    """coordinator: one machine. segments: a role of alike hosts. standby: a
    machine like the coordinator's; with it every segment has a mirror on
    another host, so there are two of them at the least. data: the disk of
    all. per_host: segments on a host; without it one per four vCPU, and one
    per eight for transactions, which come to a segment many at once. More of
    them exchange more: every pair of segments is a UDP connection to the
    cloud, which limits how many a machine may have. queries:
    analytic ones at once, they share the memory; 0 is transactions of
    `clients`. settings: the test's own, set on every instance alike."""
    chosen = ENGINES[engine].versions[version]
    shape = dict(image = "registry.stroppy.io/stroppy-io/" + chosen.image, env = {"MPP_SSH_PORT": str(_ssh_port)}, mounts = {_data: data + "/mpp"},
                 restart = "always", ulimits = {"nofile": 1048576}, ssh_group = key, ssh_dir = "/etc/mpp/ssh")
    count = lambda m: per_host or _most(1, int(m.hardware.cpu) // (4 if queries else 8))
    # When a host dies its neighbour runs the mirrors beside its own segments.
    copies = 2 if standby else 1

    def files(m):
        peers = hosts.on(segments).instances()
        ips, one = [p.ip for p in peers], peers[0].machine if peers else m
        waiting = [p.ip for p in second.on(standby).instances()] if standby else []
        primaries = count(one)
        # The coordinator sends its session's statement_mem to every segment.
        vmem = _least(_vmem(m, 1, queries), _vmem(one, primaries * copies, queries))
        share = getattr(chosen, "share", 75)
        statement = _least(vmem * 9 // 10 - 1, _most(125, vmem * share // 100 // queries) if queries else 125)
        sessions = queries or clients
        connections = _most(250, (sessions + 99) // 50 * 50)
        # The queue lets in what the memory is enough for; the catalogue's own limit is 20.
        active = _most(20, _least(queries, vmem * share // 100 // statement)) if queries else connections
        kind = "MASTER" if chosen.legacy else "COORDINATOR"
        directories = lambda name: "(%s)" % " ".join([_data + "/" + name] * primaries)
        return {
            _conf + "gpinitsystem_config": "\n".join([
                'ARRAY_NAME="stroppy"', "SEG_PREFIX=gpseg", "PORT_BASE=%d" % _port_base, "declare -a DATA_DIRECTORY=" + directories("primary"),
            ] + (["MIRROR_PORT_BASE=%d" % _mirror_base, "declare -a MIRROR_DATA_DIRECTORY=" + directories("mirror")] if standby else []) + [
                "%s_HOSTNAME=%s" % (kind, m.ip), "%s_DIRECTORY=%s/coordinator" % (kind, _data), "%s_PORT=%d" % (kind, PORT),
                "TRUSTED_SHELL=ssh", "ENCODING=UNICODE", "DATABASE_NAME=stroppy", ""]),
            _conf + "mpp-gucs-coordinator.conf": _gucs(m, 1, data, statement, connections, queries, bool(standby), chosen.legacy, settings),
            _conf + "mpp-gucs-segments.conf": _gucs(one, primaries * copies, data, statement, connections * 3, queries, bool(standby), chosen.legacy, settings),
            _conf + "mpp-init.sh": init_script(m.ip, ips + waiting),
            _conf + "mpp-cluster.sh": cluster_script(m.ip, ips, waiting[0] if waiting else "", chosen.legacy, active),
        }

    hosts = service(key + "_segments", on = segments, ready = ["CMD", "mpp-healthcheck"], ready_attempts = 60, **shape)
    second = service(key + "_standby", on = standby, ready = ["CMD", "mpp-healthcheck"], ready_attempts = 60, **shape) if standby else None
    head = service(
        key, on = coordinator, ports = [PORT], files = files, cmd = ["bash", _conf + "mpp-init.sh"], after = [hosts] + ([second] if standby else []),
        ready = ["CMD-SHELL", "mpp-healthcheck && test -f /tmp/stroppy-mpp-ready"], ready_interval = seconds(20), ready_attempts = 100, **shape
    )
    # The 9.4 forks lack several views.
    collectors = ["--no-collector.stat_user_tables", "--collector.postmaster", "--collector.stat_activity_autovacuum", "--collector.statio_user_indexes",
                  "--collector.process_idle"] + (
        ["--no-collector.wal", "--no-collector.replication", "--no-collector.replication_slot", "--no-collector.stat_progress_vacuum"] if chosen.legacy else
        ["--collector.database_wraparound"])
    watched = lambda port: "postgresql://%s:%s@127.0.0.1:%d/stroppy?sslmode=disable" % (watcher.user, watcher.password, port)
    heads = [coordinator] + ([standby] if standby else [])
    prepare = [host.sysctl(lambda m: _kernel(m, 1, queries), on = r) for r in heads] + [
        host.sysctl(lambda m: _kernel(m, count(m) * copies, queries), on = segments)] + [
        host.sysfs("/sys/kernel/mm/transparent_hugepage/" + knob, "never", on = r) for r in heads + [segments] for knob in ["enabled", "defrag"]]
    mirrored = [second, link(hosts, hosts, protocol = "postgres", port = _mirror_base, label = "mirrors")] if standby else []
    return product(
        head, PORT, protocol = "postgres", on = coordinator, name = ENGINES[engine].name, version = version,
        items = [hosts, link(hosts, hosts, protocol = "udp", port = _port_base, label = "interconnect")] + mirrored + prepare + exporter_of(
            key, coordinator, head, watched(PORT), collectors = collectors, flags = exporter_flags(engine),
            queries = queries_of(engine, chosen.legacy)) + exporter_of(
            # A segment answers a direct session in utility mode only; the first one speaks for its host.
            key + "_segments", segments, hosts, watched(_port_base) + "&options=-c%%20%s%%3Dutility" % ("gp_session_role" if chosen.legacy else "gp_role"),
            port = _port_base, collectors = collectors, flags = exporter_flags(engine), queries = settings_of(engine)),
        talks = [struct(service = hosts, protocol = "postgres", port = _port_base, label = "query parts", local = False),
                 struct(service = hosts, protocol = "ssh", port = _ssh_port, label = "cluster tools", local = False)] + (
            [struct(service = second, protocol = "postgres", port = PORT, label = "standby", local = False)] if standby else []),
    )
