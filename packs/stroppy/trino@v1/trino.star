# Trino: one cluster over every machine of a role. Its catalog, its storage
# and whoever checks its queries are handed to it.
load("@stand", "service")
load("stroppy/lakekeeper@v1", "catalog_url")
load("stroppy/std@v1", "product", "to")
load("stroppy/ranger@v1", "trino_plugin")

VERSION = "484"
PORT = 8080
_user = "stroppy"

client = struct(driver = "trino", pool = None, options = {})

def trino(on, catalog, s3, access, authz = None, key = "trino", heap_percent = 80, traces = True):
    """The first machine is the coordinator and works too. s3: the storage as
    every machine of `on` sees it, a product on each of them. authz: the
    ranger that checks its queries. traces: a span for every query and its
    stages, sent to the machine's agent."""
    first = on.first()

    def files(m):
        lead = server.on(first).ip
        heap = int(m.hardware.ram_gb) * heap_percent // 100
        config = [
            "coordinator=%s" % ("true" if m.ip == lead else "false"), "http-server.http.port=%d" % PORT, "discovery.uri=http://%s:%d" % (lead, PORT),
            "query.max-memory-per-node=%dGB" % (heap * 40 // 100), "query.max-memory=%dGB" % (heap * 40 // 100 * on.count),
        ]
        if m.ip == lead:
            # A join's dynamic filters pass the 16 MB default at scale.
            config += ["node-scheduler.include-coordinator=true", "scheduler.http-client.max-response-content-length=256MB"]
        if traces:
            # The agent's intake is in the environment of every container.
            config += ["tracing.enabled=true", "otel.exporter.protocol=http/protobuf",
                       "otel.exporter.endpoint=${ENV:OTEL_EXPORTER_OTLP_ENDPOINT}/v1/traces"]
        out = {
            "/etc/trino/config.properties": "\n".join(config) + "\n",
            "/etc/trino/node.properties": "node.environment=stroppy\nnode.id=%s\nnode.data-dir=/data/trino\n" % m.name,
            "/etc/trino/jvm.config": "\n".join([
                "-server", "-Xmx%dG" % heap, "-XX:+UseG1GC", "-XX:G1HeapRegionSize=32M", "-XX:+ExplicitGCInvokesConcurrent",
                "-XX:+ExitOnOutOfMemoryError", "-XX:-OmitStackTraceInFastThrow", "-XX:ReservedCodeCacheSize=512M",
                "-Djdk.attach.allowAttachSelf=true", "-Djdk.nio.maxCachedBufferSize=2000000", "-Dfile.encoding=UTF-8", ""]),
            "/etc/trino/catalog/iceberg.properties": "\n".join([
                "connector.name=iceberg", "iceberg.catalog.type=rest", "iceberg.rest-catalog.uri=" + catalog_url(catalog.service.on(catalog.on).ip),
                "iceberg.rest-catalog.warehouse=" + catalog.warehouse, "fs.native-s3.enabled=true", "s3.endpoint=http://127.0.0.1:%d" % s3.port,
                "s3.region=" + access.region, "s3.path-style-access=true", "s3.aws-access-key=" + access.key, "s3.aws-secret-key=" + access.secret, ""]),
        }
        if authz != None:
            out.update(trino_plugin(authz.service.on(authz.on).ip))
        return out

    server = service(
        key, on = on, image = "trinodb/trino:" + VERSION, ports = [PORT], files = files, restart = "always", ulimits = {"nofile": 1048576},
        after = [catalog.ready] + ([authz.service] if authz != None else []), ready = ["/usr/lib/trino/bin/health-check"],
        # Trino answers its metrics to a named user only.
        scrape = "%s@:%d/metrics" % (_user, PORT),
    )
    return product(
        server, PORT, protocol = "http", on = on, cluster = struct(port = PORT, label = "exchange"),
        talks = [to(catalog, label = "table metadata"), to(s3, label = "data", local = True)] +
                ([to(authz, label = "policies")] if authz != None else []),
    )

def url(host, schema, catalog = "iceberg"):
    return "http://%s@%s:%d?catalog=%s&schema=%s" % (_user, host, PORT, catalog, schema)
