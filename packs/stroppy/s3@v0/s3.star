# stroppy/s3: the shared shape of an S3-compatible storage under test.
#
# Every storage runs on four nodes with four data disks each (the document's
# minimal cluster form) and survives the loss of one node, each in its own
# way; the storage package says how in `redundancy`. Clients never call one
# node: every client machine runs a balancer on 127.0.0.1:9000 over all
# four, so a storage is not measured through one node's network.
load("@stand", "disk", "job", "role", "service")
load("@test", "input")
load("stroppy/std@v0/haproxy.star", "tcp_config")

# The stand is disposable and private to its run: these credentials open
# only its own bucket.
ACCESS_KEY = "stroppy"
SECRET_KEY = "stroppy-local-only"
REGION = "us-east-1"
BUCKET = "warehouse"
WAREHOUSE = "s3://" + BUCKET + "/"
AWS_ENV = {"AWS_ACCESS_KEY_ID": ACCESS_KEY, "AWS_SECRET_ACCESS_KEY": SECRET_KEY, "AWS_REGION": REGION}

NODES = 4
DRIVES = 4
PORT = 9000
# What a client machine calls: its own balancer.
ENDPOINT = "http://127.0.0.1:%d" % PORT

_proxy_config = "/usr/local/etc/haproxy/haproxy.cfg"
# A query or a load is silent on one connection for minutes.
_proxy_timeout = 86400

# Nonreplicated disks come in steps of 93 GB.
storage_disk_gb = input.int("storage_disk_gb", min = 93, max = 262144, default = 93, unit = "GB", group = "machines")

def storage_role():
    """Four 16-vCPU nodes, each with four nonreplicated data disks /data1../data4."""
    return role("storage", count = NODES, size = "l", mem = "standard", disks = [
        disk("d%d" % n, gb = lambda i: i.storage_disk_gb, cls = "nonreplicated", mount = "/data%d" % n)
        for n in range(1, DRIVES + 1)
    ])

def drives():
    """The data disks of a storage node: (container path, mount) pairs."""
    return [("/data%d" % n, "d%d" % n) for n in range(1, DRIVES + 1)]

def peers(svc, storage):
    """The storage service's instances in one order on every node."""
    return sorted(svc.on(storage).instances(), key = lambda p: p.machine.name)

def bucket(svc, storage):
    """Creates the bucket through one node once the cluster answers."""
    return job("create_bucket", on = storage.first(), after = [svc], image = "curlimages/curl:8.23.0",
               cmd = ["--silent", "--show-error", "--fail", "--max-time", "30",
                      "--retry", "60", "--retry-delay", "2", "--retry-all-errors",
                      "--aws-sigv4", "aws:amz:" + REGION + ":s3", "--user", ACCESS_KEY + ":" + SECRET_KEY,
                      "-X", "PUT", "http://127.0.0.1:%d/%s" % (PORT, BUCKET)],
               security_opt = ["no-new-privileges"])

def balancer(on, svc, storage, check_path, after = []):
    """The balancer of a client role over every storage node."""
    return service(
        "s3_" + on.key, on = on, image = "haproxy:3.0", ports = [PORT],
        files = lambda m: {_proxy_config: tcp_config(PORT, PORT, peers(svc, storage), check_path, PORT, _proxy_timeout)},
        ready = ["CMD", "bash", "-ec", "haproxy -c -f %s; exec 3<>/dev/tcp/127.0.0.1/%d" % (_proxy_config, PORT)],
        restart = "always", after = after,
    )

def storage(name, version, subject, deploy, check_path, redundancy, inputs = []):
    """An S3 storage under test.

    deploy(i, storage_role) answers (service, items): the storage service on
    the role and everything it needs; the family adds the role, the bucket
    and the balancers. redundancy names how it survives a lost node."""
    return struct(name = name, version = version, subject = subject, deploy = deploy,
                  check_path = check_path, redundancy = redundancy,
                  inputs = [storage_disk_gb] + inputs)

def stand(engine, i, clients):
    """The storage on its role, with a balancer on every client role.

    Answers struct(items, balancers): balancers by client role key, for what
    must start after the storage answers on that machine."""
    node = storage_role()
    svc, items = engine.deploy(i, node)
    made = bucket(svc, node)
    balancers = {c.key: balancer(c, svc, node, engine.check_path, after = [made]) for c in clients}
    return struct(items = [node] + items + [made] + balancers.values(), balancers = balancers)

s3 = struct(storage = storage, stand = stand, storage_disk_gb = storage_disk_gb)
