load("@stand", "service")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "PORT", "SECRET_KEY", "drives", "peers", "s3")

# MinIO publishes no community images since October 2025: ours is built
# from the release tag (`make minio-image`, deployments/minio).
VERSION = "RELEASE.2025-10-15T17-29-55Z"
# Pinned by digest: docker.stroppy.io resolves a name it does not host
# through Docker Hub, GHCR and Quay proxies.
IMAGE = "docker.stroppy.io/stroppy-io/minio:" + VERSION + "@sha256:ff70d257555023ee3932c0f3dbba9de01a1830a9d93f95082dc4c7ff116c44a5"

def server_cmd(ips):
    """The server line of every node: every drive of every node in one order,
    from which MinIO forms one erasure set of 16 drives. Endpoints are listed,
    not given as a range: the machines' addresses are not one."""
    endpoints = ["http://%s:%d%s" % (ip, PORT, path) for ip in ips for path, _ in drives()]
    return ["server"] + endpoints + ["--address", ":%d" % PORT, "--console-address", ":9001"]

def _deploy(i, storage):
    svc = service(
        "minio", on = storage, image = IMAGE, ports = [PORT, 9001],
        cmd = lambda m: server_cmd([p.ip for p in peers(svc, storage)]),
        env = {"MINIO_ROOT_USER": ACCESS_KEY, "MINIO_ROOT_PASSWORD": SECRET_KEY,
               # 4 parity of 16: a node's four drives may be lost.
               "MINIO_STORAGE_CLASS_STANDARD": "EC:4",
               "MINIO_PROMETHEUS_AUTH_TYPE": "public"},
        mounts = {path: key + "/minio" for path, key in drives()},
        ready = ["curl", "--fail", "--silent", "http://127.0.0.1:%d/minio/health/live" % PORT],
        ulimits = {"nofile": 1048576},
        scrape = ":%d/minio/v2/metrics/cluster" % PORT,
        restart = "always",
    )
    return s3.deployed(svc, [svc])

minio = s3.storage("MinIO", VERSION, "'MinIO " + VERSION + " · EC 12+4'", _deploy,
                   check_path = "/minio/health/live", redundancy = "ec_12_4")
