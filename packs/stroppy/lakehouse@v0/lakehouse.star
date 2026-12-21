# stroppy/lakehouse: an Iceberg REST catalog and a SQL engine over a storage
# of stroppy/s3, with Apache Ranger checking every query. Three engine nodes
# (the document's form): the catalog, its database and Ranger on the first,
# the engine on all three. Every engine node
# reaches the storage through its own balancer on 127.0.0.1:9000.
load("@stand", "job", "role", "service")
load("@test", "input")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "BUCKET", "ENDPOINT", "REGION", "SECRET_KEY")

ENGINE_NODES = 3
CATALOG_PORT = 8181
# Not 9100: the platform's node exporter listens there on every machine.
CATALOG_METRICS_PORT = 9184
TRINO_PORT = 8080
# stroppy passes its warehouse both as the catalog's warehouse and as the
# data location, and takes only s3://bucket/prefix: the catalog's warehouse
# is named by its location.
PREFIX = "lakehouse"
WAREHOUSE = "s3://%s/%s" % (BUCKET, PREFIX)
NAMESPACE = "tpcds"

LAKEKEEPER_IMAGE = "quay.io/lakekeeper/catalog:v0.15.3"
RANGER_IMAGE = "apache/ranger:2.9.0"
RANGER_PORT = 6080
RANGER_SERVICE = "stroppy_trino"
# The stand is disposable and private to its run; Ranger's password rules
# want letters, digits and a sign.
_ranger_password = "rangerR0cks!"
# The image's install.properties with the database and the address on this
# machine and no audit store: the plugins do not audit (see
# ranger-trino-audit.xml), so nothing reads one.
_ranger_install = """PYTHON_COMMAND_INVOKER=python3
RANGER_ADMIN_LOG_DIR=/var/log/ranger
RANGER_PID_DIR_PATH=/var/run/ranger
DB_FLAVOR=POSTGRES
SQL_CONNECTOR_JAR=/usr/share/java/postgresql.jar
RANGER_ADMIN_LOGBACK_CONF_FILE=/opt/ranger/admin/ews/webapp/WEB-INF/classes/conf/logback.xml
db_root_user=postgres
db_host=127.0.0.1
db_name=ranger
postgres_core_file=db/postgres/optimized/current/ranger_core_db_postgres.sql
postgres_audit_file=db/postgres/xa_audit_db_postgres.sql
mysql_core_file=db/mysql/optimized/current/ranger_core_db_mysql.sql
mysql_audit_file=db/mysql/xa_audit_db.sql
audit_store=
audit_solr_urls=
audit_solr_collection_name=ranger_audits
audit_elasticsearch_urls=
audit_elasticsearch_port=9200
audit_elasticsearch_protocol=http
audit_elasticsearch_user=elastic
audit_elasticsearch_password=elasticsearch
audit_elasticsearch_index=ranger_audits
audit_elasticsearch_bootstrap_enabled=true
policymgr_external_url=http://127.0.0.1:6080
policymgr_http_enabled=true
unix_user=ranger
unix_user_pwd=ranger
unix_group=ranger
oracle_core_file=
sqlserver_core_file=
sqlanywhere_core_file=
cred_keystore_filename=
XAPOLICYMGR_DIR=$PWD
app_home=$PWD/ews/webapp
TMPFILE=$PWD/.fi_tmp
LOGFILE=$PWD/logfile
LOGFILES=\"$LOGFILE\"
JAVA_BIN='java'
JAVA_VERSION_REQUIRED='1.8'
ranger_admin_max_heap_size=1g
PATCH_RETRY_INTERVAL=120
STALE_PATCH_ENTRY_HOLD_TIME=10
hadoop_conf=
authentication_method=UNIX
spnego_principal=
spnego_keytab=
token_valid=
admin_principal=
admin_keytab=
lookup_principal=
lookup_keytab=
audit_jaas_client_loginModuleName=
audit_jaas_client_loginModuleControlFlag=
audit_jaas_client_option_useKeyTab=
audit_jaas_client_option_storeKey=
audit_jaas_client_option_useTicketCache=
audit_jaas_client_option_serviceName=
audit_jaas_client_option_keyTab=
audit_jaas_client_option_principal=
"""
# Replaces the image's sample services with the stand's Trino service. Its
# default policies give the service's user, the one stroppy connects as,
# every access.
_ranger_services = """# The stand's Trino service in Ranger and the one policy the benchmark needs:
# its user may do everything on every catalog, schema, table and column.
import time
from apache_ranger.client.ranger_client import RangerClient
from apache_ranger.model.ranger_service import RangerService
from apache_ranger.model.ranger_policy import RangerPolicy, RangerPolicyItem, RangerPolicyItemAccess, RangerPolicyResource

client = RangerClient("http://127.0.0.1:6080", ("admin", "rangerR0cks!"))
for _ in range(60):
    try:
        client.find_services()
        break
    except Exception:
        time.sleep(5)
if client.get_service("stroppy_trino") is None:
    client.create_service(RangerService({"name": "stroppy_trino", "type": "trino",
                                         "configs": {"username": "stroppy", "password": "stroppy",
                                                     "jdbc.driverClassName": "io.trino.jdbc.TrinoDriver",
                                                     "jdbc.url": "jdbc:trino://127.0.0.1:8080"}}))
print("services", [s.name for s in client.find_services()])
"""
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

catalog = input.choice("catalog", ["lakekeeper"], default = "lakekeeper", facet = "system")
engine = input.choice("engine", ["trino"], default = "trino", facet = "system")

def engine_role():
    """Three 16-vCPU nodes with the most memory per vCPU the ladder has."""
    return role("engine", count = ENGINE_NODES)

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
    return [db, migrate, server, bootstrap, warehouse], warehouse, db

def _ranger(engines, db):
    return service(
        "ranger", on = engines.first(), image = RANGER_IMAGE, ports = [RANGER_PORT], after = [db],
        env = {"POSTGRES_PASSWORD": "postgres", "RANGER_DB_USER": "rangeradmin", "RANGER_DB_PASSWORD": _ranger_password},
        files = {"/home/ranger/scripts/ranger-admin-install.properties": _ranger_install,
                 "/home/ranger/scripts/create-ranger-services.py": _ranger_services},
        # Ready once the stand's service exists, not when the web server answers.
        ready = ["curl", "--fail", "--silent", "--output", "/dev/null", "--user", "admin:" + _ranger_password,
                 "http://127.0.0.1:%d/service/public/v2/api/service/name/%s" % (RANGER_PORT, RANGER_SERVICE)],
        restart = "always",
    )

def _prop(name, value):
    return "  <property><name>%s</name><value>%s</value></property>" % (name, value)

def ranger_files(ranger_ip):
    """Trino's access control through Ranger: the plugin downloads the
    service's policies with basic auth and checks every query against them."""
    return {
        "/etc/trino/access-control.properties": "\n".join([
            "access-control.name=ranger",
            "ranger.service.name=" + RANGER_SERVICE,
            "ranger.plugin.config.resource=/etc/trino/ranger-trino-security.xml,/etc/trino/ranger-trino-audit.xml",
            "",
        ]),
        "/etc/trino/ranger-trino-security.xml": "\n".join(["<configuration>"] + [_prop(n, v) for n, v in [
            ("ranger.plugin.trino.service.name", RANGER_SERVICE),
            ("ranger.plugin.trino.policy.rest.url", "http://%s:%d" % (ranger_ip, RANGER_PORT)),
            ("ranger.plugin.trino.policy.source.impl", "org.apache.ranger.admin.client.RangerAdminRESTClient"),
            ("ranger.plugin.trino.policy.rest.client.username", "admin"),
            ("ranger.plugin.trino.policy.rest.client.password", _ranger_password),
            ("ranger.plugin.trino.policy.pollIntervalMs", "30000"),
            ("ranger.plugin.trino.policy.cache.dir", "/tmp/ranger-cache"),
        ]] + ["</configuration>", ""]),
        "/etc/trino/ranger-trino-audit.xml": "\n".join(["<configuration>", _prop("xasecure.audit.is.enabled", "false"), "</configuration>", ""]),
    }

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
        # The coordinator pulls each join's dynamic filter domains from the
        # workers through its scheduler client: past the 16 MB default the
        # query fails with "Buffering capacity exceeded". Workers have no
        # scheduler client and refuse the property.
        config.append("scheduler.http-client.max-response-content-length=256MB")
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

def _trino(engines, catalog_ready, ranger):
    first = engines.first()
    svc = service(
        "trino", on = engines, image = TRINO_IMAGE, ports = [TRINO_PORT], after = [catalog_ready, ranger],
        # The coordinator, the catalog and Ranger all live on the first engine node.
        files = lambda m: dict(trino_files(m, svc.on(first).ip, svc.on(first).ip, _heap_gb(m)).items() +
                               ranger_files(svc.on(first).ip).items()),
        ready = ["/usr/lib/trino/bin/health-check"], ulimits = {"nofile": 1048576}, restart = "always",
    )
    return [svc], svc

def stand(i, engines, balancer):
    """The catalog and the engine on the engine role; `balancer` is the
    storage's balancer on that role."""
    catalog_items, ready, db = _lakekeeper(engines, [balancer])
    ranger = _ranger(engines, db)
    engine_items, query = _trino(engines, ready, ranger)
    return struct(items = catalog_items + [ranger] + engine_items, query = query)

def trino_url(st):
    return "http://stroppy@%s:%d?catalog=iceberg&schema=%s" % (st.trino.first().ip, TRINO_PORT, NAMESPACE)

def catalog_uri(st):
    return "http://%s:%d/catalog" % (st.catalog.first().ip, CATALOG_PORT)

lakehouse = struct(inputs = [catalog, engine], engine_role = engine_role, stand = stand,
                   trino_url = trino_url, catalog_uri = catalog_uri, warehouse = WAREHOUSE, names = NAMES)
