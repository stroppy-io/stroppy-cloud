# SeaweedFS: masters under Raft, a volume server, a filer and an S3 gateway on
# every machine.
load("@stand", "service")
load("stroppy/std@v1", "product")
load("stroppy/s3@v1", "PORT", "access", "bucket_jobs", "in_order")

VERSION = "4.57"
_master, _metrics = 9333, 9327
_filer, _identities = "/etc/seaweedfs/filer.toml", "/etc/seaweedfs/s3.json"

def seaweedfs(on, disks, buckets = [], key = "seaweedfs", copies = 2):
    """on: a role. disks: the keys of its disks, each mounted at /<key>.
    copies: of every volume, each on a machine of its own."""
    # Raft takes an odd number of masters.
    masters = 3 if on.count >= 3 else 1

    def cmd(m):
        ips = in_order(server, on)
        return ["server", "-ip=" + m.ip, "-ip.bind=0.0.0.0", "-master=" + ("true" if m.ip in ips[:masters] else "false"), "-master.dir=/data/meta",
                "-master.peers=" + ",".join(["%s:%d" % (ip, _master) for ip in ips[:masters]]), "-master.defaultReplication=00%d" % (copies - 1),
                "-dir=" + ",".join(["/data/" + d for d in disks]), "-volume.max=0", "-filer", "-s3", "-s3.port=%d" % PORT,
                "-s3.config=" + _identities, "-metricsPort=%d" % _metrics]

    server = service(
        key, on = on, image = "chrislusf/seaweedfs:" + VERSION, ports = [PORT, _master, 8080, 8888, 18080, 18888, 19333], restart = "always",
        # The image's entrypoint drops to a user that does not own the disks.
        entrypoint = ["/usr/bin/weed"], cmd = cmd, ulimits = {"nofile": 1048576},
        files = {_filer: '[leveldb2]\nenabled = true\ndir = "/data/meta/filerldb2"\n', _identities: json.encode({"identities": [{
            "name": "stand", "credentials": [{"accessKey": access.key, "secretKey": access.secret}],
            "actions": ["Admin", "Read", "Write", "List", "Tagging"]}]})},
        mounts = dict([("/data/" + d, d + "/seaweedfs") for d in disks] + [("/data/meta", disks[0] + "/seaweedfs-meta")]),
        ready = ["curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:%d/healthz" % PORT], scrape = ":%d/metrics" % _metrics,
    )
    made = bucket_jobs(buckets, on.first(), server)
    return product(server, PORT, protocol = "http", items = made, on = on, access = access, made = made,
                   cluster = struct(port = 18080, label = "volumes"), healthy = struct(path = "/healthz", port = PORT))
