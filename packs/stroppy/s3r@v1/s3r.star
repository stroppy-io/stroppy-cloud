# Picodata S3R: one cluster over the machines and the disks it is given.
load("@stand", "host", "service")
load("@test", "pick")
load("stroppy/std@v1", "product")
load("stroppy/s3@v1", "PORT", "access", "bucket_jobs", "in_order")

VERSION = "2.3.0"
_image = "registry.stroppy.io/stroppy-io/s3r:" + VERSION + "@sha256:c3b1280a14775e1355936b37763879761d1d173422d4ab120a32e539af907619"
_iproto, _http, _pgproto, _fragments = 3001, 5327, 4327, 8700
_state = "/var/lib/picodata"
# Of the records about objects; the objects themselves are coded.
_copies = 3
_password = "Stroppy-stand-s3r-1"

def _config(ip, ips, memtx_gb):
    n = ips.index(ip) if ip in ips else 0
    group = n // _copies + 1

    def listen(port, pad):
        return ["%s%s" % (" " * pad, line) for line in [
            "enabled: true", 'listen: "0.0.0.0:%d"' % port, 'advertise: "%s:%d"' % (ip, port), "tls:", "    enabled: false"]]

    return "\n".join([
        "cluster:", "    name: s3r-stand", "    tier:", "        default:", "            replication_factor: %d" % _copies,
        "            can_vote: true", "            bucket_count: 300", "            wal_mode: fsync",
        "instance:", "    name: default_%d_%d" % (group, n % _copies + 1), "    replicaset_name: default_%d" % group, "    tier: default",
        "    peer: [%s]" % ", ".join(['"%s:%d"' % (p, _iproto) for p in ips]), "    share_dir: /usr/share/picodata",
        "    failure_domain:", "        host: node%d" % (n + 1), "    memtx:", "        memory: %d" % (memtx_gb << 30),
        "    http:"] + listen(_http, 8) + ["    pgproto:"] + listen(_pgproto, 8) + [
        "    iproto:", "        enabled: true", '        listen: "0.0.0.0:%d"' % _iproto, '        advertise: "%s:%d"' % (ip, _iproto),
        "    plugin:", "        s3r:", "            service:", "                s3r_api:", "                    listener:"] + listen(PORT, 24) + [
        "                s3r_storage:", "                    listener:"] + listen(_fragments, 24) + [""])

def _init(disks, capacity_gib, data, parity):
    plugin = "ALTER PLUGIN s3r " + VERSION
    drives = ",".join(['{"path":"%s/s3r/%s","failure_domain":"hba=%s","capacity":"%dGiB"}' % (_state, d, d, capacity_gib) for d in disks])
    return "\n".join([
        "ALTER USER admin WITH PASSWORD '%s' WAIT APPLIED LOCALLY;" % _password, "CREATE PLUGIN s3r %s;" % VERSION,
        plugin + " ADD SERVICE s3r_storage TO TIER default;", plugin + " ADD SERVICE s3r_meta TO TIER default;",
        plugin + " ADD SERVICE s3r_api TO TIER default;", plugin + " SET migration_context.storage_tier = 'default';",
        # The extent the vendor recommends; a disk needs room for sixteen.
        plugin + " SET migration_context.extent_size = '1GiB';", plugin + " SET migration_context.engine = 'memtx';",
        plugin + " SET migration_context.unlogged = '';", "ALTER PLUGIN s3r MIGRATE TO %s;" % VERSION,
        plugin + " SET s3r_storage.disks = '[%s]';" % drives,
        plugin + " SET s3r_storage.erasure = '[{\"k\":%d,\"m\":%d}]';" % (data, parity),
        'GRANT "s3r_superuser" TO "admin";', plugin + " ENABLE;",
        plugin + ' SET s3r_api.credentials = \'[{"access_key":"%s","secret_key":"%s","pico_user":"admin"}]\';' % (access.key, access.secret), "",
    ])

# What the Metrics tab of a run watches on it.
metrics = [
    pick("s3r_requests", expr = "sum by (op) (rate(s3r_requests_total[1m]))"),
    pick("s3r_latency", expr = "histogram_quantile(0.99, sum by (le, op) (rate(s3r_request_duration_seconds_bucket[1m])))"),
    pick("s3r_bytes", expr = "sum by (direction) (rate(s3r_request_bytes_total[1m]))"),
    pick("s3r_running", expr = "sum(s3r_requests_in_flight)"),
    pick("s3r_disk", expr = 'sum by ("graphene.agent", disk) (rate(s3r_disk_io_time_seconds_total[1m]))'),
    pick("s3r_rejected", expr = "sum(rate(s3r_admission_rejected_total[1m]))"),
    pick("s3r_degraded", expr = "max(s3r_pg_degraded)"),
]

def s3r(on, disks, buckets = [], key = "s3r", erasure = (2, 2)):
    """on: a role. disks: the keys of its disks, each mounted at /<key>.
    erasure: data and parity fragments, each on a machine of its own.
    buckets: created once the cluster serves."""
    if on.count < erasure[0] + erasure[1]:
        fail("s3r codes objects %d+%d and needs %d machines, the role has %d" % (erasure[0], erasure[1], erasure[0] + erasure[1], on.count))

    if on.count % _copies != 0:
        fail("s3r keeps its records on three machines each: the role has %d, which three does not divide" % on.count)

    server = service(
        key, on = on, image = _image, ports = [PORT, _iproto, _http, _pgproto, _fragments], restart = "always",
        scrape = ":%d/metrics" % _http, ulimits = {"nofile": 1048576},
        files = lambda m: {
            "/etc/picodata/picodata.yml": _config(m.ip, in_order(server, on), int(m.hardware.ram_gb) // 4),
            # S3R claims a disk whole when it formats it: a tenth is left to the filesystem.
            "/etc/picodata/init.sql": _init(disks, int(m.disk(disks[0]).gb) * 1000000000 * 9 // 10 // (1 << 30), erasure[0], erasure[1]),
        },
        # The image runs init.sql on the first node, once every instance is online.
        env = lambda m: {"S3R_INIT_ENABLED": "true" if in_order(server, on)[:1] == [m.ip] else "false", "S3R_INIT_EXPECT_INSTANCES": str(on.count)},
        mounts = dict([("%s/s3r/%s" % (_state, d), d + "/s3r") for d in disks] + [(_state, disks[0] + "/s3r-instance")]),
        # Picodata calls io_uring_setup, which Docker's default profile refuses.
        security_opt = ["seccomp=unconfined"],
        ready = ["CMD", "curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:%d/-/ready" % PORT],
    )
    # The image runs as picodata (999); the disks are mounts of their own.
    owned = [host.dir("/%s/stroppy/s3r" % d, mode = "0750", owner = "999:999", on = on) for d in disks]
    owned.append(host.dir("/%s/stroppy/s3r-instance" % disks[0], mode = "0750", owner = "999:999", on = on))
    made = bucket_jobs(buckets, on.first(), server)
    return product(server, PORT, protocol = "http", items = owned + made, on = on, cluster = struct(port = _iproto, label = "raft and fragments"),
                   access = access, healthy = struct(path = "/-/ready", port = PORT), made = made)
