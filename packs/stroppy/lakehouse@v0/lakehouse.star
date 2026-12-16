# stroppy/lakehouse: an Iceberg REST catalog and a SQL engine over a storage
# of stroppy/s3. Three engine nodes (the document's form): the catalog and
# its database on the first, the engine on all three. Every engine node
# reaches the storage through its own balancer on 127.0.0.1:9000.
load("@stand", "job", "role", "service")
load("@test", "input")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "BUCKET", "ENDPOINT", "REGION", "SECRET_KEY")

ENGINE_NODES = 3
CATALOG_PORT = 8181
CATALOG_METRICS_PORT = 9100
TRINO_PORT = 8080
# stroppy passes its warehouse both as the catalog's warehouse and as the
# data location, and takes only s3://bucket/prefix: the catalog's warehouse
# is named by its location.
PREFIX = "lakehouse"
WAREHOUSE = "s3://%s/%s" % (BUCKET, PREFIX)
NAMESPACE = "tpcds"

LAKEKEEPER_IMAGE = "quay.io/lakekeeper/catalog:v0.15.3"
TRINO_IMAGE = "trinodb/trino:484"
_pg_url = "postgresql://postgres:postgres@127.0.0.1:5432/lakekeeper"
_lk_env = {
    "LAKEKEEPER__PG_DATABASE_URL_READ": _pg_url,
    "LAKEKEEPER__PG_DATABASE_URL_WRITE": _pg_url,
    # The catalog holds only this disposable stand's storage credential.
    "LAKEKEEPER__PG_ENCRYPTION_KEY": "stroppy-disposable-stand",
    # Containers share the machine's network, and 9000, Lakekeeper's own
    # metrics port, is the storage balancer's.
    "LAKEKEEPER__METRICS_PORT": str(CATALOG_METRICS_PORT),
}

# What the run table calls each choice.
NAMES = {"lakekeeper": "Lakekeeper", "trino": "Trino 484"}

catalog = input.choice("catalog", ["lakekeeper"], default = "lakekeeper")
engine = input.choice("engine", ["trino"], default = "trino")

def engine_role():
    """Three 16-vCPU nodes with the most memory per vCPU the ladder has."""
    return role("engine", count = ENGINE_NODES, size = "l", mem = "highmem")

def warehouse_body():
    """The Lakekeeper warehouse on the stand's storage, through the local
    balancer. stroppy's Iceberg client signs its own requests: no remote
    signing, no STS."""
    return json.encode({
        "warehouse-name": WAREHOUSE,
        "project-id": "00000000-0000-0000-0000-000000000000",
        "storage-profile": {
            "type": "s3", "bucket": BUCKET, "key-prefix": PREFIX, "endpoint": ENDPOINT, "region": REGION,
            "path-style-access": True, "flavor": "s3-compat", "sts-enabled": False, "remote-signing-enabled": False,
        },
        "storage-credential": {"type": "s3", "credential-type": "access-key",
                               "access-key-id": ACCESS_KEY, "secret-access-key": SECRET_KEY},
    })

def _lakekeeper(engines, after):
    first = engines.first()
    db = service("catalog_db", on = first, image = "postgres:17", ports = [5432],
                 env = {"POSTGRES_PASSWORD": "postgres", "POSTGRES_DB": "lakekeeper"},
                 ready = ["pg_isready", "-U", "postgres", "-d", "lakekeeper"], restart = "always")
    migrate = job("catalog_migrate", on = first, after = [db], image = LAKEKEEPER_IMAGE, cmd = ["migrate"], env = _lk_env)
    server = service("catalog", on = first, after = [migrate] + after, image = LAKEKEEPER_IMAGE, ports = [CATALOG_PORT],
                     cmd = ["serve"], env = _lk_env, ready = ["/home/nonroot/lakekeeper", "healthcheck"], restart = "always",
                     scrape = ":%d/metrics" % CATALOG_METRICS_PORT)
    curl = ["--silent", "--show-error", "--fail", "--max-time", "60", "--retry", "30", "--retry-delay", "2",
            "--retry-all-errors", "-H", "Content-Type: application/json", "-X", "POST"]
    base = "http://127.0.0.1:%d/management/v1/" % CATALOG_PORT
    bootstrap = job("catalog_bootstrap", on = first, after = [server], image = "curlimages/curl:8.23.0",
                    cmd = curl + ["--data", json.encode({"accept-terms-of-use": True}), base + "bootstrap"])
    warehouse = job("catalog_warehouse", on = first, after = [bootstrap], image = "curlimages/curl:8.23.0",
                    cmd = curl + ["--data", warehouse_body(), base + "warehouse"])
    return [db, migrate, server, bootstrap, warehouse], warehouse

def trino_files(m, coordinator_ip, catalog_ip, heap_gb):
    """Trino's configuration on one engine node. Every node works, the
    coordinator too: three nodes, not two, carry the queries."""
    coordinator = m.ip == coordinator_ip
    per_node = heap_gb * 40 // 100
    config = [
        "coordinator=" + ("true" if coordinator else "false"),
        "http-server.http.port=%d" % TRINO_PORT,
        "discovery.uri=http://%s:%d" % (coordinator_ip, TRINO_PORT),
        "query.max-memory-per-node=%dGB" % per_node,
        "query.max-memory=%dGB" % (per_node * ENGINE_NODES),
    ]
    if coordinator:
        config.append("node-scheduler.include-coordinator=true")
    return {
        "/etc/trino/config.properties": "\n".join(config) + "\n",
        "/etc/trino/node.properties": "node.environment=stroppy\nnode.id=%s\nnode.data-dir=/data/trino\n" % m.name,
        "/etc/trino/jvm.config": "\n".join([
            "-server", "-Xmx%dG" % heap_gb, "-XX:+UseG1GC", "-XX:G1HeapRegionSize=32M",
            "-XX:+ExplicitGCInvokesConcurrent", "-XX:+ExitOnOutOfMemoryError", "-XX:+HeapDumpOnOutOfMemoryError",
            "-XX:-OmitStackTraceInFastThrow", "-XX:ReservedCodeCacheSize=512M", "-Djdk.attach.allowAttachSelf=true",
            "-Djdk.nio.maxCachedBufferSize=2000000", "-Dfile.encoding=UTF-8", "",
        ]),
        "/etc/trino/catalog/iceberg.properties": "\n".join([
            "connector.name=iceberg",
            "iceberg.catalog.type=rest",
            "iceberg.rest-catalog.uri=http://%s:%d/catalog" % (catalog_ip, CATALOG_PORT),
            "iceberg.rest-catalog.warehouse=" + WAREHOUSE,
            "fs.native-s3.enabled=true",
            "s3.endpoint=" + ENDPOINT,
            "s3.region=" + REGION,
            "s3.path-style-access=true",
            "s3.aws-access-key=" + ACCESS_KEY,
            "s3.aws-secret-key=" + SECRET_KEY,
            "",
        ]),
    }

def _heap_gb(m):
    # A fifth of the machine stays with the system and the balancer.
    return int(m.hardware.ram_gb) * 8 // 10

def _trino(engines, catalog_ready):
    first = engines.first()
    svc = service(
        "trino", on = engines, image = TRINO_IMAGE, ports = [TRINO_PORT], after = [catalog_ready],
        # The coordinator and the catalog both live on the first engine node.
        files = lambda m: trino_files(m, svc.on(first).ip, svc.on(first).ip, _heap_gb(m)),
        ready = ["/usr/lib/trino/bin/health-check"], ulimits = {"nofile": 1048576}, restart = "always",
    )
    return [svc], svc

def stand(i, engines, balancer):
    """The catalog and the engine on the engine role; `balancer` is the
    storage's balancer on that role."""
    catalog_items, ready = _lakekeeper(engines, [balancer])
    engine_items, query = _trino(engines, ready)
    return struct(items = catalog_items + engine_items, query = query)

def trino_url(st):
    return "http://stroppy@%s:%d?catalog=iceberg&schema=%s" % (st.trino.first().ip, TRINO_PORT, NAMESPACE)

def catalog_uri(st):
    return "http://%s:%d/catalog" % (st.catalog.first().ip, CATALOG_PORT)

lakehouse = struct(inputs = [catalog, engine], engine_role = engine_role, stand = stand,
                   trino_url = trino_url, catalog_uri = catalog_uri, warehouse = WAREHOUSE, names = NAMES)
