# The Greenplum family: one coordinator and primary segments over the hosts of
# a role, no mirrors (docs/tuning/mpp.md).
load("@stand", "host", "link", "service")
load("@test", "input", "seconds")
load("mpp_scripts.star", "cluster_script", "init_script")
load("stroppy/postgres@v1", "PORT", "exporter_of", postgres_client = "client")
load("stroppy/std@v1", "product")

_data, _conf, _port_base, _ssh_port = "/data/mpp", "/etc/stroppy/", 6000, 2222
# legacy: the forks of Greenplum 6, on PostgreSQL 9.4.
RELEASES = {
    "greenplum-7.1.0": struct(name = "Greenplum", version = "7.1.0", image = "greenplum:7.1.0@sha256:3dc3788f52cdad0e3b382719e4621d068bc9010cc5bc2a96d0b2eef4c47fa76a", legacy = False),
    "greenplum-6.27.1": struct(name = "Greenplum", version = "6.27.1", image = "greenplum:6.27.1@sha256:98900f6dc33ac483bb89119f52670b689e84a72181f61d9f194ea9852894f6ca", legacy = True),
    "greengage-7.5.1": struct(name = "Greengage", version = "7.5.1", image = "greengage:7.5.1@sha256:4b43daf101b75a0f1ede061f78a2b1f7686a002afdc038c33c4bff2ab4e48797", legacy = False),
    "greengage-6.32.0": struct(name = "Greengage", version = "6.32.0", image = "greengage:6.32.0@sha256:8825741d9d5bac20f774b3c341bd5cf8bf8975c9dbdd973d762b8a516c20ac49", legacy = True),
    "warehousepg-7.6.1": struct(name = "WarehousePG", version = "7.6.1", image = "warehousepg:7.6.1-whpg@sha256:b2422dbd9dd63a75afa005befb2790191e1159bb81aa0c9d7636c28175b52329", legacy = False),
    "warehousepg-6.27.7": struct(name = "WarehousePG", version = "6.27.7", image = "warehousepg:6.27.7-whpg@sha256:369f735049b56e583a95673301f1461dfe82c823ddc40408443b9c5ec08c0017", legacy = True),
    "opengpdb-6.30.2": struct(name = "OpenGPDB", version = "6.30.2", image = "opengpdb:6.30.2@sha256:4be443c8967d1896e61e5fa35428faccc631bb9801fe30b2c527d1dc07d1931c", legacy = True),
    "cloudberry-2.1.0": struct(name = "Cloudberry", version = "2.1.0", image = "cloudberry:2.1.0-incubating@sha256:31b1c6ba0b571667d05c6abfda3d3959e22f5ebdb232602110b8d49d05b519c1", legacy = False),
}

fields = struct(release = input.choice("release", RELEASES.keys(), default = "greengage-7.5.1", facet = "system"))
client = postgres_client
# What stroppy calls its schema: tables spread over the segments.
DIALECT = "gp"

def url(host, port = PORT):
    return "postgresql://stroppy:stroppy@%s:%d/stroppy?sslmode=disable" % (host, port)

def _least(a, b):
    return a if a < b else b

def _most(a, b):
    return a if a > b else b

def _vmem(m, instances):
    """MB of memory one instance on this machine may take."""
    ram = int(m.hardware.ram_gb * 1024)
    return (ram - (3072 if ram > 32768 else 2048)) * 9 // 10 // instances

def _gucs(m, instances, vmem, statement, connections, legacy, given):
    ram = int(m.hardware.ram_gb * 1024)
    out = {
        "gp_vmem_protect_limit": vmem, "max_statement_mem": "%dMB" % (vmem * 9 // 10), "statement_mem": "%dMB" % statement,
        "work_mem": "%dMB" % _least(1024, _most(32, ram // 10 // instances)), "effective_cache_size": "%dMB" % (ram // 2 // instances),
        "runaway_detector_activation_percent": 100, "gp_resource_manager": "queue", "optimizer": "on", "gp_autostats_mode": "none",
        "gp_max_packet_size": 1420, "gp_interconnect_queue_depth": 16, "gp_interconnect_snd_queue_depth": 16, "max_connections": connections,
        "gp_fts_probe_timeout": 600, "gp_fts_probe_interval": 600, "gp_segment_connect_timeout": 1800,
    }
    if not legacy:
        out.update(autovacuum = "off", max_wal_size = "4096MB")
    out.update(given)
    return "".join(["%s = %s\n" % (name, out[name]) for name in out])

def _kernel(m, instances):
    ram = int(m.hardware.ram_gb * 1024)
    small = ram <= 65536
    return {
        "vm.swappiness": 1, "vm.overcommit_memory": 2, "vm.overcommit_ratio": _least(100, _most(50, 100 - 100 * 26 * instances * _vmem(m, instances) // 1000 // ram)),
        "vm.dirty_ratio": 10 if small else _most(1, 409600 // ram), "vm.dirty_background_ratio": 3 if small else _most(1, 153600 // ram),
        "vm.max_map_count": 262144, "vm.nr_hugepages": 0, "vm.min_free_kbytes": ram * 1024 * 3 // 100, "kernel.sem": "250 32000 100 128",
        "fs.file-max": 2097152, "fs.aio-max-nr": 1048576, "net.core.somaxconn": 4096, "net.core.rmem_max": 16777216, "net.core.wmem_max": 16777216,
        "net.ipv4.tcp_keepalive_time": 300, "net.ipv4.tcp_keepalive_intvl": 30, "net.ipv4.tcp_keepalive_probes": 5,
    }

def mpp(coordinator, segments, release, key = "mpp", data = "data", per_host = 0, sessions = 1, settings = {}):
    """coordinator: one machine. segments: a role of alike hosts. data: the
    disk of both. per_host: segments on a host, one per two vCPU without it.
    sessions: queries at once, they share the memory. settings: the test's
    own, set on the coordinator and every segment alike."""
    chosen = RELEASES[release]
    image = "registry.stroppy.io/stroppy-io/" + chosen.image
    shape = dict(image = image, env = {"MPP_SSH_PORT": str(_ssh_port)}, mounts = {_data: data + "/mpp"}, restart = "always",
                 ulimits = {"nofile": 1048576}, ssh_group = key, ssh_dir = "/etc/mpp/ssh")
    count = lambda m: per_host or _most(1, int(m.hardware.cpu) // 2)

    def files(m):
        peers = hosts.on(segments).instances()
        ips, one = [p.ip for p in peers], peers[0].machine if peers else m
        instances = count(one)
        # The coordinator sends its session's statement_mem to every segment.
        vmem = _least(_vmem(m, 1), _vmem(one, instances))
        statement = _least(vmem * 9 // 10 - 1, _most(125, vmem * 3 // 4 // _most(1, sessions)))
        connections = _most(250, (sessions + 99) // 50 * 50)
        kind = "MASTER" if chosen.legacy else "COORDINATOR"
        return {
            _conf + "gpinitsystem_config": "\n".join([
                'ARRAY_NAME="stroppy"', "SEG_PREFIX=gpseg", "PORT_BASE=%d" % _port_base, "declare -a DATA_DIRECTORY=(%s)" % " ".join([_data + "/primary"] * instances),
                "%s_HOSTNAME=%s" % (kind, m.ip), "%s_DIRECTORY=%s/coordinator" % (kind, _data), "%s_PORT=%d" % (kind, PORT),
                "TRUSTED_SHELL=ssh", "ENCODING=UNICODE", "DATABASE_NAME=stroppy", ""]),
            _conf + "mpp-gucs-coordinator.conf": _gucs(m, 1, _vmem(m, 1), statement, connections, chosen.legacy, settings),
            _conf + "mpp-gucs-segments.conf": _gucs(one, instances, _vmem(one, instances), statement, connections * 3, chosen.legacy, settings),
            _conf + "mpp-init.sh": init_script(m.ip, ips), _conf + "mpp-cluster.sh": cluster_script(m.ip, ips, chosen.legacy),
        }

    hosts = service(key + "_segments", on = segments, ready = ["CMD", "mpp-healthcheck"], ready_attempts = 60, **shape)
    head = service(
        key, on = coordinator, ports = [PORT], files = files, cmd = ["bash", _conf + "mpp-init.sh"], after = [hosts],
        ready = ["CMD-SHELL", "mpp-healthcheck && test -f /tmp/stroppy-mpp-ready"], ready_interval = seconds(20), ready_attempts = 100, **shape
    )
    # Only what a common user reads; the 9.4 forks lack several views.
    collectors = ["--no-collector.wal", "--no-collector.stat_user_tables", "--collector.postmaster", "--collector.stat_activity_autovacuum", "--collector.statio_user_indexes"] + (
        ["--no-collector.replication", "--no-collector.replication_slot", "--no-collector.stat_progress_vacuum"] if chosen.legacy else ["--collector.database_wraparound"])
    prepare = [host.sysctl(lambda m: _kernel(m, 1), on = coordinator), host.sysctl(lambda m: _kernel(m, count(m)), on = segments)] + [
        host.sysfs("/sys/kernel/mm/transparent_hugepage/" + knob, "never", on = r) for r in [coordinator, segments] for knob in ["enabled", "defrag"]]
    return product(
        head, PORT, protocol = "postgres", on = coordinator, name = chosen.name, version = chosen.version,
        items = [hosts, link(hosts, hosts, protocol = "udp", port = _port_base, label = "interconnect")] + prepare + exporter_of(
            key, coordinator, head, url("127.0.0.1"), collectors = collectors, queries = {}) + exporter_of(
            # A segment answers a direct session in utility mode only; the first one speaks for its host.
            key + "_segments", segments, hosts, url("127.0.0.1", _port_base) + "&options=-c%%20%s%%3Dutility" % ("gp_session_role" if chosen.legacy else "gp_role"),
            port = _port_base, collectors = collectors, queries = {}),
        talks = [struct(service = hosts, protocol = "postgres", port = _port_base, label = "query parts", local = False),
                 struct(service = hosts, protocol = "ssh", port = _ssh_port, label = "cluster tools", local = False)],
    )
