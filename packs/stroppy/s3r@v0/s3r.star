load("@stand", "host", "service")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "NODES", "PORT", "SECRET_KEY", "drives", "peers", "s3")

VERSION = "2.3.0"
# A copy of docker-picodata.binary.picodata.io/s3r in our registry, pinned
# by digest: docker.stroppy.io resolves a name it does not host through
# Docker Hub, GHCR and Quay proxies.
IMAGE = "docker.stroppy.io/stroppy-io/s3r:" + VERSION + "@sha256:c3b1280a14775e1355936b37763879761d1d173422d4ab120a32e539af907619"
_config = "/etc/picodata/picodata.yml"
_init = "/etc/picodata/init.sql"
_instance = "/var/lib/picodata"
# The container's disks: S3R formats a directory, not a device.
_disk = _instance + "/s3r/d%d"
_iproto = 3001
_http = 5327
_pgproto = 4327
_fragments = 8700
# The stand is disposable and private to its run.
_password = "Stroppy-stand-s3r-1"
# Metadata lives in memtx on every instance: a quarter of the node's memory.
_memtx_bytes = 16 << 30
# The extent size the vendor recommends. A disk with room for four extents
# never formed its first group ("position_full"); one with room for sixteen
# did, and a 93 GB disk holds seventy-seven.
_extent = "1GiB"

def config(ip, ips):
    """picodata.yml of one node: instance n of the one replicaset, every
    node a voter and a failure domain of its own, S3 on the family's port."""
    n = ips.index(ip) + 1

    def listener(port, pad):
        return "\n".join([pad + line for line in [
            "enabled: true",
            'listen: "0.0.0.0:%d"' % port,
            'advertise: "%s:%d"' % (ip, port),
            "tls:",
            "    enabled: false",
        ]])

    return "\n".join([
        "cluster:",
        "    name: s3r-stand",
        "    tier:",
        "        default:",
        "            replication_factor: %d" % len(ips),
        "            can_vote: true",
        "            bucket_count: 300",
        "            wal_mode: fsync",
        "instance:",
        "    name: default_1_%d" % n,
        "    replicaset_name: default_1",
        "    tier: default",
        "    peer: [%s]" % ", ".join(['"%s:%d"' % (p, _iproto) for p in ips]),
        "    share_dir: /usr/share/picodata",
        "    failure_domain:",
        "        host: node%d" % n,
        "    memtx:",
        "        memory: %d" % _memtx_bytes,
        "    http:",
        listener(_http, " " * 8),
        "    pgproto:",
        listener(_pgproto, " " * 8),
        "    iproto:",
        "        enabled: true",
        '        listen: "0.0.0.0:%d"' % _iproto,
        '        advertise: "%s:%d"' % (ip, _iproto),
        "    plugin:",
        "        s3r:",
        "            service:",
        "                s3r_api:",
        "                    listener:",
        listener(PORT, " " * 24),
        "                s3r_storage:",
        "                    listener:",
        listener(_fragments, " " * 24),
        "",
    ])

def init_sql(disk_gb):
    """The plugin's setup, run once by the first node when all four are
    online: four disks per node, each its own failure subdomain under the
    node, objects coded 2+2, the stand's key mapped to the admin."""
    capacity = disk_gb * 1000000000 * 9 // 10 // (1 << 30)
    disks = ",".join(['{"path":"%s","failure_domain":"hba=d%d","capacity":"%dGiB"}' % (_disk % n, n, capacity)
                      for n in range(1, len(drives()) + 1)])
    plugin = "ALTER PLUGIN s3r " + VERSION
    return "\n".join([
        "ALTER USER admin WITH PASSWORD '%s' WAIT APPLIED LOCALLY;" % _password,
        "CREATE PLUGIN s3r %s;" % VERSION,
        plugin + " ADD SERVICE s3r_storage TO TIER default;",
        plugin + " ADD SERVICE s3r_meta TO TIER default;",
        plugin + " ADD SERVICE s3r_api TO TIER default;",
        plugin + " SET migration_context.storage_tier = 'default';",
        plugin + " SET migration_context.extent_size = '%s';" % _extent,
        plugin + " SET migration_context.engine = 'memtx';",
        plugin + " SET migration_context.unlogged = '';",
        "ALTER PLUGIN s3r MIGRATE TO %s;" % VERSION,
        plugin + " SET s3r_storage.disks = '[%s]';" % disks,
        plugin + """ SET s3r_storage.erasure = '[{"k":2,"m":2}]';""",
        'GRANT "s3r_superuser" TO "admin";',
        plugin + " ENABLE;",
        plugin + """ SET s3r_api.credentials = '[{"access_key":"%s","secret_key":"%s","pico_user":"admin"}]';""" % (ACCESS_KEY, SECRET_KEY),
        "",
    ])

def node_env(ip, ips):
    """The image's entrypoint runs init.sql on the first node only, once all
    instances are online."""
    first = ips.index(ip) == 0
    return {"S3R_INIT_ENABLED": "true" if first else "false", "S3R_INIT_EXPECT_INSTANCES": str(NODES)}

def _deploy(i, storage):
    svc = service(
        "s3r", on = storage, image = IMAGE, ports = [PORT, _iproto, _http, _pgproto, _fragments],
        files = lambda m: {
            _config: config(m.ip, [p.ip for p in peers(svc, storage)]),
            _init: init_sql(i.storage_disk_gb),
        },
        env = lambda m: node_env(m.ip, [p.ip for p in peers(svc, storage)]),
        # The instance's own files beside the first disk's extents.
        mounts = dict([(_disk % n, "d%d/s3r" % n) for n in range(1, len(drives()) + 1)] + [(_instance, "d1/s3r-instance")]),
        # Picodata calls io_uring_setup, which Docker's default profile refuses.
        security_opt = ["seccomp=unconfined"],
        ulimits = {"nofile": 1048576},
        scrape = ":%d/metrics" % _http,
        ready = ["CMD", "curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:%d/-/ready" % PORT],
        restart = "always",
    )
    # The image runs as picodata (999) and owns only the root of its
    # instance directory; the disks are separate mounts.
    owned = [host.dir(path, mode = "0750", owner = "999:999", on = storage)
             for path in ["/data%d/stroppy/s3r" % n for n in range(1, len(drives()) + 1)] + ["/data1/stroppy/s3r-instance"]]
    return s3.deployed(svc, owned + [svc])

s3r = s3.storage("Picodata S3R", VERSION, "'Picodata S3R " + VERSION + " · EC 2+2'", _deploy,
                 check_path = "/-/ready", redundancy = "ec_2_2")
