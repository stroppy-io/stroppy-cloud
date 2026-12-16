load("@stand", "service")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "PORT", "SECRET_KEY", "drives", "peers", "s3")

VERSION = "4.57"
IMAGE = "chrislusf/seaweedfs:" + VERSION
_master_port = 9333
_metrics_port = 9327
# Raft takes an odd number of masters: three of the four nodes.
MASTERS = 3
# Every directory of the server lives under /data: data disks /data/1..4 and
# the masters' and the filer's metadata on the first disk.
_meta = "/data/meta"
_filer_toml = "/etc/seaweedfs/filer.toml"
_s3_json = "/etc/seaweedfs/s3.json"

def data_dirs():
    return ["/data/%d" % n for n in range(1, len(drives()) + 1)]

def server_cmd(ip, ips):
    """weed server of one node: the first three nodes are the masters, every
    node a volume server, a filer and an S3 gateway; 001 keeps a second copy
    of every volume on another node."""
    masters = ",".join(["%s:%d" % (p, _master_port) for p in ips[:MASTERS]])
    return [
        "server", "-ip=" + ip, "-ip.bind=0.0.0.0",
        "-master=" + ("true" if ip in ips[:MASTERS] else "false"),
        "-master.dir=" + _meta, "-master.peers=" + masters,
        "-master.defaultReplication=001",
        "-dir=" + ",".join(data_dirs()), "-volume.max=0",
        "-filer", "-s3", "-s3.port=%d" % PORT, "-s3.config=" + _s3_json,
        "-metricsPort=%d" % _metrics_port,
    ]

def _files():
    # Each filer keeps its metadata in its own LevelDB; the filers follow
    # each other's changes.
    return {
        _filer_toml: '[leveldb2]\nenabled = true\ndir = "%s/filerldb2"\n' % _meta,
        _s3_json: json.encode({"identities": [{
            "name": "stand",
            "credentials": [{"accessKey": ACCESS_KEY, "secretKey": SECRET_KEY}],
            "actions": ["Admin", "Read", "Write", "List", "Tagging"],
        }]}),
    }

def _deploy(i, storage):
    mounts = {path: key + "/seaweedfs" for path, (_, key) in zip(data_dirs(), drives())}
    mounts[_meta] = drives()[0][1] + "/seaweedfs-meta"
    svc = service(
        "seaweedfs", on = storage, image = IMAGE, ports = [PORT, _master_port, 8080, 8888, 18080, 18888, 19333],
        # The image's entrypoint hands /data to an unprivileged user only when
        # /data itself is foreign; the disks are mounted below it, so weed
        # runs as the container's root like the other storages.
        entrypoint = ["/usr/bin/weed"],
        cmd = lambda m: server_cmd(m.ip, [p.ip for p in peers(svc, storage)]),
        files = _files(), mounts = mounts,
        ready = ["curl", "--fail", "--silent", "http://127.0.0.1:%d/healthz" % PORT],
        ulimits = {"nofile": 1048576},
        scrape = ":%d/metrics" % _metrics_port,
        restart = "always",
    )
    return s3.deployed(svc, [svc])

seaweedfs = s3.storage("SeaweedFS", VERSION, "'SeaweedFS " + VERSION + " · 2 copies'", _deploy,
                       check_path = "/healthz", redundancy = "replicas_2")
