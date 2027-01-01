# Garage: whole copies of every object, each on a machine of its own.
load("@stand", "job", "service")
load("@test", "pick")
load("stroppy/std@v1", "product")
load("stroppy/s3@v1", "PORT", "bucket_jobs", "in_order", _shared = "access")

VERSION = "2.6.0"
_conf, _rpc, _admin = "/etc/garage.toml", 3901, 3903
_rpc_secret = "5374726f707079206761726167652072706320736563726574206f6e6c792121"
_admin_token = "stroppy-stand-admin"

# An AWS SDK adds a signed checksum after the data by default, and Garage counts
# that signature wrong: https://git.deuxfleurs.fr/Deuxfleurs/garage/issues/1549.
# The data itself stays signed without it.
access = struct(key = _shared.key, secret = _shared.secret, region = _shared.region,
                env = dict(_shared.env, AWS_REQUEST_CHECKSUM_CALCULATION = "WHEN_REQUIRED"))

def _config(ip, disks, gb, copies):
    return "\n".join([
        'metadata_dir = "/meta"', "data_dir = [ %s ]" % ", ".join(['{ path = "/%s", capacity = "%dG" }' % (d, gb) for d in disks]),
        # Parquet is compressed already, and an engine writes it in parts of tens of
        # megabytes: the default 1 MiB block makes a file of thousands of pieces.
        # Flushed as the other storages flush: an answered write is on the disk.
        'block_size = "8MiB"', 'compression_level = "none"', "metadata_fsync = true", "data_fsync = true",
        'db_engine = "lmdb"', "replication_factor = %d" % copies, 'rpc_bind_addr = "[::]:%d"' % _rpc, 'rpc_public_addr = "%s:%d"' % (ip, _rpc),
        'rpc_secret = "%s"' % _rpc_secret, "[s3_api]", 's3_region = "%s"' % access.region, 'api_bind_addr = "[::]:%d"' % PORT,
        "[admin]", 'api_bind_addr = "[::]:%d"' % _admin, 'admin_token = "%s"' % _admin_token, "",
    ])

_bootstrap = """# Forms the Garage cluster through the admin API of its nodes: connects them,
# gives each node its own zone and an equal share, applies the layout, imports
# the stand's key and lets it create buckets. Repeating it changes nothing.
import json
import sys
import time
import urllib.request

token, rpc_port, key_id, secret, capacity = sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4], int(sys.argv[5])
ips = sys.argv[6:]


def call(ip, path, body=None):
    req = urllib.request.Request(
        f"http://{ip}:3903/v2/{path}",
        method="GET" if body is None else "POST",
        data=None if body is None else json.dumps(body).encode(),
        headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
    )
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.load(r)


def node_id(ip):
    for _ in range(150):
        try:
            return next(iter(call(ip, "GetNodeInfo?node=self")["success"]))
        except OSError:
            time.sleep(2)
    raise SystemExit(f"garage on {ip} does not answer")


ids = {ip: node_id(ip) for ip in ips}
first = ips[0]
call(first, "ConnectClusterNodes", [f"{ids[ip]}@{ip}:{rpc_port}" for ip in ips])
layout = call(first, "GetClusterLayout")
if not layout["roles"]:
    roles = [{"id": ids[ip], "zone": f"node{n}", "capacity": capacity, "tags": []} for n, ip in enumerate(ips)]
    call(first, "UpdateClusterLayout", {"roles": roles})
    call(first, "ApplyClusterLayout", {"version": layout["version"] + 1})
if key_id not in [k["id"] for k in call(first, "ListKeys")]:
    call(first, "ImportKey", {"accessKeyId": key_id, "secretAccessKey": secret, "name": "stand"})
call(first, f"UpdateKey?id={key_id}", {"allow": {"createBucket": True}})
for _ in range(150):
    health = call(first, "GetClusterHealth")
    if health["status"] == "healthy" and health["partitionsAllOk"] == health["partitions"]:
        print("garage serves on", len(ips), "nodes")
        sys.exit(0)
    time.sleep(2)
raise SystemExit(f"garage is not healthy: {health}")
"""

def _line(expr, label, value):
    """An expression as one named line of a panel."""
    return 'label_replace(%s, "%s", "%s", "", "")' % (expr, label, value)

# What the Metrics tab of a run watches on it.
metrics = [
    pick("garage_requests", expr = "sum by (api_endpoint) (rate(api_s3_request_counter[1m]))"),
    pick("garage_errors", expr = "sum by (api_endpoint, status_code) (rate(api_s3_error_counter[1m]))"),
    pick("garage_latency", expr = "histogram_quantile(0.99, sum by (le, api_endpoint) (rate(api_s3_request_duration_bucket[1m])))"),
    pick("garage_disk", expr = " or ".join([_line("sum(rate(block_bytes_read[1m]))", "way", "read"), _line("sum(rate(block_bytes_written[1m]))", "way", "written")])),
    pick("garage_block_write", expr = "histogram_quantile(0.99, sum by (le) (rate(block_write_duration_bucket[1m])))"),
    pick("garage_rpc", expr = "histogram_quantile(0.99, sum by (le, rpc_endpoint) (rate(rpc_duration_bucket[1m])))"),
    pick("garage_resync", expr = "sum(block_resync_queue_length)"),
]

def garage(on, disks, buckets = [], key = "garage", copies = 3):
    """on: a role. disks: the keys of its disks, each mounted at /<key>."""
    if on.count < copies:
        fail("garage keeps %d copies on machines of their own, the role has %d" % (copies, on.count))

    server = service(
        key, on = on, image = "dxflrs/garage:v" + VERSION, ports = [PORT, _rpc, _admin], restart = "always", ulimits = {"nofile": 1048576},
        cmd = ["/garage", "-c", _conf, "server"], files = lambda m: {_conf: _config(m.ip, disks, int(m.disk(disks[0]).gb), copies)},
        mounts = dict([("/" + d, d + "/garage") for d in disks] + [("/meta", disks[0] + "/garage-meta")]), scrape = ":%d/metrics" % _admin,
    )
    # Equal shares: every machine has the same disks.
    form = job(key + "_bootstrap", on = on.first(), after = [server], image = "python:3.13-alpine", files = {"/bootstrap.py": _bootstrap},
               cmd = lambda m: ["python", "-I", "/bootstrap.py", _admin_token, str(_rpc), access.key, access.secret,
                                str(int(m.disk(disks[0]).gb) * len(disks) * 1000000000)] + in_order(server, on))
    made = bucket_jobs(buckets, on.first(), form)
    return product(server, PORT, protocol = "http", items = [form] + made, on = on, access = access, made = made,
                   cluster = struct(port = _rpc, label = "copies"), healthy = struct(path = "/health", port = _admin))
