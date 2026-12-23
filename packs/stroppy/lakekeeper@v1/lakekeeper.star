# Lakekeeper: an Iceberg REST catalog. Its database and its storage are
# handed to it.
load("@stand", "job", "service")
load("stroppy/postgres@v1", pg_url = "url")
load("stroppy/std@v1", "product", "to")

VERSION = "0.15.3"
PORT = 8181
# Containers share the machine's network, and 9000, its own metrics port, is
# where storages listen.
_metrics = 9184
_image = "quay.io/lakekeeper/catalog:v" + VERSION

def lakekeeper(on, db, s3, access, bucket, prefix = "lakehouse", key = "catalog", database = "lakekeeper"):
    """on: one machine. db: a postgres holding `database`. s3: the storage as
    this machine sees it, a product on the same machine (a proxy) or the
    storage itself. The warehouse is s3://<bucket>/<prefix>."""
    near = db.on == on
    warehouse = "s3://%s/%s" % (bucket, prefix)

    def env(m):
        dsn = pg_url("127.0.0.1" if near else db.service.on(db.on).ip, db.port, database)
        return {"LAKEKEEPER__PG_DATABASE_URL_READ": dsn, "LAKEKEEPER__PG_DATABASE_URL_WRITE": dsn,
                "LAKEKEEPER__PG_ENCRYPTION_KEY": "stroppy-disposable-stand", "LAKEKEEPER__METRICS_PORT": str(_metrics)}

    migrate = job(key + "_migrate", on = on, after = [db.service], image = _image, cmd = ["migrate"], env = env)
    server = service(
        key, on = on, after = [migrate, s3.service], image = _image, ports = [PORT], cmd = ["serve"], env = env, restart = "always",
        ready = ["/home/nonroot/lakekeeper", "healthcheck"], scrape = ":%d/metrics" % _metrics, logs = "json",
    )
    post = ["-fsS", "--max-time", "60", "--retry", "30", "--retry-delay", "2", "--retry-all-errors", "-H", "Content-Type: application/json", "-X", "POST", "--data"]
    api = "http://127.0.0.1:%d/management/v1/" % PORT
    start = job(key + "_bootstrap", on = on, after = [server], image = "curlimages/curl:8.23.0",
                cmd = post + [json.encode({"accept-terms-of-use": True}), api + "bootstrap"])
    ready = job(key + "_warehouse", on = on, after = [start], image = "curlimages/curl:8.23.0", cmd = post + [json.encode({
        "warehouse-name": warehouse, "project-id": "00000000-0000-0000-0000-000000000000",
        "storage-profile": {"type": "s3", "bucket": bucket, "key-prefix": prefix, "endpoint": "http://127.0.0.1:%d" % s3.port, "region": access.region,
                            "path-style-access": True, "flavor": "s3-compat", "sts-enabled": False, "remote-signing-enabled": False},
        "storage-credential": {"type": "s3", "credential-type": "access-key", "access-key-id": access.key, "secret-access-key": access.secret},
    }), api + "warehouse"])
    return product(server, PORT, protocol = "http", items = [migrate, start, ready], on = on, warehouse = warehouse, ready = ready,
                   talks = [to(db, label = "catalog state", local = near), to(s3, label = "table metadata", local = True)])

def catalog_url(host):
    return "http://%s:%d/catalog" % (host, PORT)
