# MinIO over every disk it is given, in erasure sets of up to sixteen. Its images have not
# been published since October 2025: ours is built from the release tag.
load("@stand", "service")
load("@test", "pick")
load("stroppy/std@v1", "product")
load("stroppy/s3@v1", "PORT", "access", "bucket_jobs", "in_order")

VERSION = "2025-10-15"
_image = "registry.stroppy.io/stroppy-io/minio:RELEASE.2025-10-15T17-29-55Z@sha256:ff70d257555023ee3932c0f3dbba9de01a1830a9d93f95082dc4c7ff116c44a5"

def _line(expr, label, value):
    """An expression as one named line of a panel."""
    return 'label_replace(%s, "%s", "%s", "", "")' % (expr, label, value)

# What the Metrics tab of a run watches on it.
metrics = [
    pick("minio_requests", expr = "sum by (name) (rate(minio_api_requests_total[1m]))"),
    pick("minio_errors", expr = "sum by (name) (rate(minio_api_requests_errors_total[1m]))"),
    pick("minio_ttfb", expr = "histogram_quantile(0.99, sum by (le, name) (rate(minio_api_requests_ttfb_seconds_distribution[1m])))"),
    pick("minio_bytes", expr = " or ".join([_line("sum(rate(minio_api_requests_traffic_received_bytes[1m]))", "way", "in"),
                                            _line("sum(rate(minio_api_requests_traffic_sent_bytes[1m]))", "way", "out")])),
    # MinIO names the waiting ones only while there are any.
    pick("minio_waiting", expr = " or ".join([_line("sum(minio_api_requests_%s_total)" % kind, "requests", kind) for kind in ["inflight", "waiting"]])),
    pick("minio_drive", expr = 'max by ("graphene.agent", drive) (minio_system_drive_api_latency_micros)'),
    pick("minio_space", expr = 'sum by ("graphene.agent") (minio_system_drive_used_bytes)'),
]

def minio(on, disks, buckets = [], key = "minio", parity = 4):
    """on: a role. disks: the keys of its disks, each mounted at /<key>.
    parity: how many drives of a set may be lost, MinIO's own default for sets
    of eight and more."""
    server = service(
        key, on = on, image = _image, ports = [PORT, 9001], restart = "always", ulimits = {"nofile": 1048576},
        # Every drive of every machine, listed in one order: the addresses are not a
        # range. A set takes drives in a row, so machines take turns: six machines
        # of four drives give two sets with two drives of each machine.
        cmd = lambda m: ["server"] + ["http://%s:%d/%s" % (ip, PORT, d) for d in disks for ip in in_order(server, on)] +
                        ["--address", ":%d" % PORT, "--console-address", ":9001"],
        env = {"MINIO_ROOT_USER": access.key, "MINIO_ROOT_PASSWORD": access.secret, "MINIO_PROMETHEUS_AUTH_TYPE": "public",
               "MINIO_STORAGE_CLASS_STANDARD": "EC:%d" % parity},
        mounts = {"/" + d: d + "/minio" for d in disks},
        ready = ["curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:%d/minio/health/live" % PORT],
        scrape = ":%d/minio/metrics/v3" % PORT,
    )
    made = bucket_jobs(buckets, on.first(), server)
    return product(server, PORT, protocol = "http", items = made, on = on, access = access, made = made,
                   cluster = struct(port = PORT, label = "erasure set"), healthy = struct(path = "/minio/health/live", port = PORT))
