load("@stand", "job", "service")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "PORT", "REGION", "SECRET_KEY", "drives", "peers", "s3")

VERSION = "v2.6.0"
IMAGE = "dxflrs/garage:" + VERSION
_config = "/etc/garage.toml"
_meta = "/meta"
_rpc_port = 3901
_admin_port = 3903
# The stand is disposable and private to its run.
_rpc_secret = "5374726f707079206761726167652072706320736563726574206f6e6c792121"
_admin_token = "stroppy-stand-admin"

def config(ip, disk_gb):
    """garage.toml of one node: metadata on the first disk beside its data,
    every data disk its own directory, three copies of every object."""
    data = ", ".join(['{ path = "%s", capacity = "%dG" }' % (path, disk_gb) for path, _ in drives()])
    return "\n".join([
        'metadata_dir = "%s"' % _meta,
        "data_dir = [ %s ]" % data,
        'db_engine = "lmdb"',
        "replication_factor = 3",
        'rpc_bind_addr = "[::]:%d"' % _rpc_port,
        'rpc_public_addr = "%s:%d"' % (ip, _rpc_port),
        'rpc_secret = "%s"' % _rpc_secret,
        "[s3_api]",
        's3_region = "%s"' % REGION,
        'api_bind_addr = "[::]:%d"' % PORT,
        "[admin]",
        'api_bind_addr = "[::]:%d"' % _admin_port,
        'admin_token = "%s"' % _admin_token,
        "",
    ])

# Forms the cluster through the nodes' admin API; repeating it changes nothing.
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

def bootstrap_cmd(ips, capacity_bytes):
    """The bootstrap's argv over the nodes in one order."""
    return ["python", "-I", "/bootstrap.py", _admin_token, str(_rpc_port), ACCESS_KEY, SECRET_KEY, str(capacity_bytes)] + ips

def _deploy(i, storage):
    svc = service(
        "garage", on = storage, image = IMAGE, ports = [PORT, _rpc_port, _admin_port],
        cmd = ["/garage", "-c", _config, "server"],
        files = lambda m: {_config: config(m.ip, i.storage_disk_gb)},
        mounts = dict([(path, key + "/garage") for path, key in drives()] + [(_meta, drives()[0][1] + "/garage-meta")]),
        ulimits = {"nofile": 1048576},
        scrape = ":%d/metrics" % _admin_port,
        restart = "always",
    )
    # Equal shares: every node has the same disks.
    capacity = i.storage_disk_gb * len(drives()) * 1000000000
    form = job("garage_bootstrap", on = storage.first(), after = [svc], image = "python:3.13-alpine",
               files = {"/bootstrap.py": _bootstrap},
               cmd = lambda m: bootstrap_cmd([p.ip for p in peers(svc, storage)], capacity))
    return s3.deployed(svc, [svc, form], ready = form)

garage = s3.storage("Garage", VERSION, "'Garage " + VERSION + " · 3 copies'", _deploy,
                    check_path = "/health", check_port = _admin_port, redundancy = "replicas_3")
