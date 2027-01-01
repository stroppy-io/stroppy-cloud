# Apache Polaris: an Iceberg REST catalog with principals and grants. Its
# database, its storage and whoever checks the rights are handed to it.
load("@stand", "job", "service")
load("@test", "pick")
load("stroppy/iceberg@v1", "rest")
load("stroppy/postgres@v1", "login")
load("stroppy/std@v1", "product", "to")

VERSION = "1.9.1"
PORT = 8181
_management = 8182
_realm, _name = "POLARIS", "lakehouse"
# The stand is disposable and private to its run.
ROOT = "root"
_secret, _scope = "stroppy-stand-polaris", "PRINCIPAL_ROLE:ALL"
_signature = "stroppy-stand-polaris-signs-tokens-alike"
_script = "/etc/stroppy/catalog.sh"

# What the Metrics tab of a run watches on it.
metrics = [
    pick("catalog_requests", expr = 'sum by (uri) (rate(http_server_requests_seconds_count{application="Polaris"}[1m]))'),
    pick("catalog_latency", expr = 'sum by (uri) (rate(http_server_requests_seconds_sum{application="Polaris"}[1m])) / ' +
                                   'sum by (uri) (rate(http_server_requests_seconds_count{application="Polaris"}[1m]))'),
    pick("catalog_errors", expr = 'sum by (status) (rate(http_server_requests_seconds_count{application="Polaris",status=~"4..|5.."}[1m]))'),
    pick("catalog_heap", expr = 'sum(jvm_memory_used_bytes{application="Polaris",area="heap"})'),
]

# Makes the warehouse, and lets its administrator work with the tables' files.
_make = """set -eu
ask() { curl -fsS --max-time 60 --retry 30 --retry-delay 2 --retry-all-errors "$@"; }
token=$(ask -d grant_type=client_credentials -d client_id="$CLIENT" -d client_secret="$SECRET" -d scope="$SCOPE" "$API/catalog/v1/oauth/tokens" |
    sed -n 's/.*"access_token" *: *"\\([^"]*\\)".*/\\1/p')
test -n "$token"
call() { ask -H "Authorization: Bearer $token" -H "Content-Type: application/json" "$@"; }
call -X POST --data "$CATALOG" "$API/management/v1/catalogs"
if [ -n "$GRANT" ]; then call -X PUT --data "$GRANT" "$API/management/v1/catalogs/$NAME/catalog-roles/catalog_admin/grants"; fi
"""

def warehouse(bucket, prefix = "lakehouse", scheme = "s3"):
    """scheme: s3a is what Impala reads."""
    return rest(PORT, "/api/catalog", bucket, prefix, scheme, name = _name, credential = ROOT + ":" + _secret, scope = _scope)

def polaris(on, db, s3, access, warehouse, authz = None, key = "catalog", database = "polaris", heap_gb = 2):
    """on: a role; every machine serves, and the first one makes the realm and
    the warehouse. db: a postgres holding `database`, or a proxy to it on every
    machine. s3: the storage as each of them sees it. warehouse: warehouse(...). authz: a ranger of the kind
    "polaris" that decides instead of Polaris's own grants."""
    near = db.on == on

    def store(m):
        # Its tables go to the schema that is there: it makes none itself.
        return {
            "polaris.persistence.type": "relational-jdbc", "quarkus.datasource.username": login.user, "quarkus.datasource.password": login.password,
            "quarkus.datasource.jdbc.url": "jdbc:postgresql://%s:%d/%s?currentSchema=public" % ("127.0.0.1" if near else db.service.on(db.on).ip, db.port, database),
        }

    def env(m):
        out = dict(store(m), **access.env)
        # Any of them takes a token another one gave out.
        out.update({"polaris.authentication.token-broker.type": "symmetric-key", "polaris.authentication.token-broker.symmetric-key.secret": _signature})
        out.update({"polaris.realm-context.realms": _realm, "JAVA_OPTS_APPEND": "-Xms%dg -Xmx%dg" % (heap_gb, heap_gb)})
        if authz != None:
            ranger = "polaris.authorization.ranger."
            policy = ranger + "authz.default.policy."
            out.update({
                "polaris.authorization.type": "ranger", ranger + "service-name": authz.service_name,
                policy + "source.impl": "org.apache.ranger.admin.client.RangerAdminRESTClient",
                policy + "rest.url": "http://%s:%d" % (authz.service.on(authz.on).ip, authz.port),
                policy + "rest.client.username": authz.login.user, policy + "rest.client.password": authz.login.password,
                policy + "cache.dir": "/tmp/ranger-cache", policy + "pollIntervalMs": "30000", ranger + "xasecure.audit.is.enabled": "false",
            })
        return out

    realm = job(key + "_bootstrap", on = on.first(), after = [db.service], image = "apache/polaris-admin-tool:" + VERSION, env = store,
                cmd = ["bootstrap", "-r", _realm, "-c", "%s,%s,%s" % (_realm, ROOT, _secret)])
    server = service(
        key, on = on, after = [realm, s3.service] + ([authz.service] if authz != None else []), image = "apache/polaris:" + VERSION, ports = [PORT, _management],
        env = env, restart = "always", ulimits = {"nofile": 1048576}, scrape = ":%d/q/metrics" % _management,
        ready = ["curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:%d/q/health" % _management],
    )
    ready = job(
        key + "_warehouse", on = on.first(), after = [server], image = "curlimages/curl:8.23.0", entrypoint = ["sh"], cmd = [_script], files = {_script: _make},
        env = {
            "API": "http://127.0.0.1:%d/api" % PORT, "CLIENT": ROOT, "SECRET": _secret, "SCOPE": _scope, "NAME": _name,
            "CATALOG": json.encode({"catalog": {
                "name": _name, "type": "INTERNAL",
                # stroppy clears a table together with its files.
                # The storages have no STS, so there are no keys to hand out, and
                # everyone holds the storage's own. A client takes these for its
                # defaults: left alone, the one in Go asks for keys with every
                # table, and Polaris refuses it.
                "properties": {"default-base-location": warehouse.location, "polaris.config.drop-with-purge.enabled": "true",
                               "header.X-Iceberg-Access-Delegation": "none"},
                "storageConfigInfo": {"storageType": "S3", "allowedLocations": [warehouse.location], "endpoint": "http://127.0.0.1:%d" % s3.port, "region": access.region,
                                      "pathStyleAccess": True, "stsUnavailable": True},
            }}),
            # Ranger's policies say it instead.
            "GRANT": json.encode({"type": "catalog", "privilege": "CATALOG_MANAGE_CONTENT"}) if authz == None else "",
        },
    )
    return product(server, PORT, protocol = "http", items = [realm, ready], on = on, healthy = struct(path = "/q/health", port = _management),
                   warehouse = warehouse, ready = ready,
                   talks = [to(db, label = "catalog state", local = near), to(s3, label = "table metadata", local = True)] +
                           ([to(authz, label = "policies", local = authz.on == on)] if authz != None else []))
