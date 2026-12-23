# MinIO: one erasure set over every disk it is given. Its images have not
# been published since October 2025: ours is built from the release tag.
load("@stand", "service")
load("stroppy/std@v1", "product")
load("stroppy/s3@v1", "PORT", "access", "bucket_jobs", "in_order")

VERSION = "2025-10-15"
_image = "registry.stroppy.io/stroppy-io/minio:RELEASE.2025-10-15T17-29-55Z@sha256:ff70d257555023ee3932c0f3dbba9de01a1830a9d93f95082dc4c7ff116c44a5"

def minio(on, disks, buckets = [], key = "minio", parity = None):
    """on: a role. disks: the keys of its disks, each mounted at /<key>.
    parity: how many drives of the set may be lost; by default one machine's."""
    server = service(
        key, on = on, image = _image, ports = [PORT, 9001], restart = "always", ulimits = {"nofile": 1048576},
        # Every drive of every machine, listed in one order: the addresses are not a range.
        cmd = lambda m: ["server"] + ["http://%s:%d/%s" % (ip, PORT, d) for ip in in_order(server, on) for d in disks] +
                        ["--address", ":%d" % PORT, "--console-address", ":9001"],
        env = {"MINIO_ROOT_USER": access.key, "MINIO_ROOT_PASSWORD": access.secret, "MINIO_PROMETHEUS_AUTH_TYPE": "public",
               "MINIO_STORAGE_CLASS_STANDARD": "EC:%d" % (parity if parity != None else len(disks))},
        mounts = {"/" + d: d + "/minio" for d in disks},
        ready = ["curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:%d/minio/health/live" % PORT],
        # The machine's own numbers: the cluster's would come once from each machine.
        scrape = ":%d/minio/v2/metrics/node" % PORT,
    )
    made = bucket_jobs(buckets, on.first(), server)
    return product(server, PORT, protocol = "http", items = made, on = on, access = access, made = made,
                   cluster = struct(port = PORT, label = "erasure set"), healthy = struct(path = "/minio/health/live", port = PORT))
