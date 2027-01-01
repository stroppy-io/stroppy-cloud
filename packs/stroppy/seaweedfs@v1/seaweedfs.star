# SeaweedFS: masters under Raft, a volume server, a filer and an S3 gateway on
# every machine.
load("@stand", "service")
load("@test", "pick")
load("stroppy/iceberg@v1", "rest", "through")
load("stroppy/postgres@v1", "login")
load("stroppy/s3@v1", "PORT", "access", "bucket_jobs", "in_order", "table_bucket_jobs")
load("stroppy/std@v1", "product", "to")

VERSION = "4.57"
_master, _metrics = 9333, 9327
CATALOG_PORT = 8181
_filer, _identities = "/etc/seaweedfs/filer.toml", "/etc/seaweedfs/s3.json"

def _line(expr, label, value):
    """An expression as one named line of a panel."""
    return 'label_replace(%s, "%s", "%s", "", "")' % (expr, label, value)

# What the Metrics tab of a run watches on it.
metrics = [
    pick("weed_requests", expr = "sum by (type) (rate(SeaweedFS_s3_request_total[1m]))"),
    pick("weed_errors", expr = 'sum by (type, code) (rate(SeaweedFS_s3_request_total{code=~"4..|5.."}[1m]))'),
    pick("weed_latency", expr = "histogram_quantile(0.99, sum by (le, type) (rate(SeaweedFS_s3_request_seconds_bucket[1m])))"),
    pick("weed_bytes", expr = " or ".join([_line("sum(rate(SeaweedFS_s3_bucket_traffic_received_bytes_total[1m]))", "way", "in"),
                                           _line("sum(rate(SeaweedFS_s3_bucket_traffic_sent_bytes_total[1m]))", "way", "out")])),
    pick("weed_volume", expr = "histogram_quantile(0.99, sum by (le, type) (rate(SeaweedFS_volumeServer_request_seconds_bucket[1m])))"),
    pick("weed_filer", expr = "histogram_quantile(0.99, sum by (le, type) (rate(SeaweedFS_filerStore_request_seconds_bucket[1m])))"),
    pick("weed_space", expr = "sum by (type) (SeaweedFS_volumeServer_total_disk_size)"),
]

def _store(ip, port, database):
    """Every filer keeps the names in one database: private ones behind a
    balancer would answer with different listings."""
    return "\n".join([
        "[postgres2]", "enabled = true",
        'createTable = \'CREATE TABLE IF NOT EXISTS "%s" (dirhash BIGINT, name VARCHAR(65535), directory VARCHAR(65535), meta bytea, PRIMARY KEY (dirhash, name))\'',
        'hostname = "%s"' % ip, "port = %d" % port, 'username = "%s"' % login.user, 'password = "%s"' % login.password, 'database = "%s"' % database,
        'schema = ""', 'sslmode = "disable"', "connection_max_idle = 50", "connection_max_open = 50", "connection_max_lifetime_seconds = 300", "enableUpsert = true",
        'upsertQuery = \'INSERT INTO "%[1]s" (dirhash, name, directory, meta) VALUES($1, $2, $3, $4) ' +
        "ON CONFLICT (dirhash, name) DO UPDATE SET directory=EXCLUDED.directory, meta=EXCLUDED.meta'", "",
    ])

def seaweedfs(on, disks, db, buckets = [], table_buckets = [], key = "seaweedfs", copies = 2, database = "seaweedfs"):
    """on: a role. disks: the keys of its disks, each mounted at /<key>.
    copies: of every volume, each on a machine of its own. db: a postgres that
    holds `database`, the names of the files, or a proxy to it on every machine. table_buckets: those its own
    Iceberg catalog keeps."""
    # Raft takes an odd number of masters.
    masters = 3 if on.count >= 3 else 1
    near = db.on == on

    def cmd(m):
        ips = in_order(server, on)
        return ["server", "-ip=" + m.ip, "-ip.bind=0.0.0.0", "-master=" + ("true" if m.ip in ips[:masters] else "false"), "-master.dir=/data/meta",
                "-master.peers=" + ",".join(["%s:%d" % (ip, _master) for ip in ips[:masters]]), "-master.defaultReplication=00%d" % (copies - 1),
                "-dir=" + ",".join(["/data/" + d for d in disks]), "-volume.max=0", "-filer", "-filer.maxMB=32", "-s3", "-s3.port.iceberg=%d" % CATALOG_PORT, "-s3.port=%d" % PORT,
                "-s3.config=" + _identities, "-metricsPort=%d" % _metrics]

    server = service(
        key, on = on, image = "chrislusf/seaweedfs:" + VERSION, after = [db.service], ports = [PORT, CATALOG_PORT, _master, 8080, 8888, 18080, 18888, 19333], restart = "always",
        # The image's entrypoint drops to a user that does not own the disks.
        entrypoint = ["/usr/bin/weed"], cmd = cmd, ulimits = {"nofile": 1048576},
        files = lambda m: {_filer: _store("127.0.0.1" if near else db.service.on(db.on).ip, db.port, database), _identities: json.encode({"identities": [{
            "name": "stand", "credentials": [{"accessKey": access.key, "secretKey": access.secret}],
            "actions": ["Admin", "Read", "Write", "List", "Tagging"]}]})},
        mounts = dict([("/data/" + d, d + "/seaweedfs") for d in disks] + [("/data/meta", disks[0] + "/seaweedfs-meta")]),
        ready = ["curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:%d/healthz" % PORT], scrape = ":%d/metrics" % _metrics,
    )
    made = bucket_jobs(buckets, on.first(), server) + table_bucket_jobs(table_buckets, on.first(), server)
    return product(server, PORT, protocol = "http", items = made, on = on, access = access, made = made,
                   cluster = struct(port = 18080, label = "volumes"), healthy = struct(path = "/healthz", port = PORT),
                   talks = [to(db, label = "file names", local = near)], catalog = struct(service = server, port = CATALOG_PORT, protocol = "http", on = on))

def warehouse(bucket):
    """In its own Iceberg catalog a table bucket is the whole warehouse, and the
    storage's key opens it. It takes no address but s3://."""
    return rest(CATALOG_PORT, "", bucket, "", "s3", credential = access.key + ":" + access.secret)

def own_catalog(objects, door, warehouse):
    """The catalog it keeps itself. door: a proxy on every machine that asks,
    over objects.catalog."""
    return through(struct(warehouse = warehouse, ready = objects.made[-1]), door)
