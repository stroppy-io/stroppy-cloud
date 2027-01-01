# Trino: a coordinator on a machine of its own and workers over a role. Its
# catalog and its storage are handed to it.
load("@stand", "service")
load("@test", "pick")
load("stroppy/iceberg@v1", "address_of")
load("stroppy/std@v1", "product", "to")

VERSION = "484"
PORT = 8080
_user = "stroppy"

client = struct(driver = "trino", pool = None, options = {})

def _line(expr, label, value):
    """An expression as one named line of a panel."""
    return 'label_replace(%s, "%s", "%s", "", "")' % (expr, label, value)

def _rights(warehouse):
    if warehouse.credential == None:
        return []
    return ["iceberg.rest-catalog.security=OAUTH2", "iceberg.rest-catalog.oauth2.credential=" + warehouse.credential,
            "iceberg.rest-catalog.vended-credentials-enabled=false"] + (["iceberg.rest-catalog.oauth2.scope=" + warehouse.scope] if warehouse.scope else [])

_s3 = "JMX_io_trino_filesystem_s3_NAME_iceberg_TYPE_S3FileSystemStats_ATTRIBUTE_GetObject_"

# The numbers of the JVM, by name: java.lang:* has the Runtime too, whose
# properties are text, and Trino answers 500 to the whole page over one.
_jvm = ["java.lang:type=%s" % one for one in ["Memory", "MemoryPool,*", "GarbageCollector,*", "Threading", "OperatingSystem", "ClassLoading"]]

# What the Metrics tab of a run watches on it.
metrics = [
    pick("trino_running", expr = " or ".join([_line("sum(trino_execution_name_QueryManager_%sQueries)" % kind, "queries", kind.lower()) for kind in ["Running", "Queued"]])),
    pick("trino_failed", expr = "sum(increase(trino_execution_name_QueryManager_FailedQueries[1m]))"),
    pick("trino_input", expr = 'sum by ("graphene.agent") (rate(trino_execution_name_SqlTaskManager_InputDataSize[1m]))'),
    pick("trino_memory", expr = 'sum by ("graphene.agent") (trino_memory_type_MemoryPool_name_general_ReservedBytes)'),
    pick("trino_blocked", expr = "sum(trino_execution_name_QueryManager_BlockedDrivers) / sum(trino_execution_name_QueryManager_RunningDrivers)"),
    pick("trino_gc", expr = "(%s) / 1000" % " + ".join(['sum by ("graphene.agent") (rate(JMX_java_lang_NAME_G1_%s_TYPE_GarbageCollector_ATTRIBUTE_CollectionTime[1m]))' % one for one in ["Young_Generation", "Old_Generation", "Concurrent_GC"]])),
    pick("trino_s3_reads", expr = "sum(rate(%sCalls_TotalCount[1m]))" % _s3),
    pick("trino_s3_latency", expr = 'max by ("graphene.agent") (%sLatency_OneMinute_P99)' % _s3),
]

def trino(head, on, catalog, s3, access, key = "trino", heap_percent = 80, traces = False):
    """head: a role of one machine, the coordinator, which plans the queries and
    works on none. on: a role, the workers. catalog: as the head sees it. s3:
    doors(...) to the storage on both roles. traces: a span for every query
    and its stages, sent to the machine's agent, and for every read of the
    storage too: millions in minutes on large tables."""
    lead = head.first()

    def heap(m):
        return int(m.hardware.ram_gb) * heap_percent // 100

    def files(m, leads):
        address = "http://%s:%d" % (server.on(lead).ip, PORT)
        workers = [p.machine for p in worker.on(on).instances()]
        config = [
            "coordinator=%s" % ("true" if leads else "false"), "http-server.http.port=%d" % PORT, "discovery.uri=" + address,
            "metrics.jmx-object-names=" + "|".join(["io.trino.filesystem.s3:*", "io.trino.plugin.base.metrics:*", "java.nio:*"] + _jvm),
            "query.max-memory-per-node=%dGB" % (heap(m) * 40 // 100),
            "query.max-memory=%dGB" % (heap(workers[0] if workers else m) * 40 // 100 * on.count),
        ]
        if leads:
            # A join's dynamic filters pass the 16 MB default at scale.
            config += ["node-scheduler.include-coordinator=false", "scheduler.http-client.max-response-content-length=256MB"]
        if traces:
            # The agent's intake is in the environment of every container.
            config += ["tracing.enabled=true", "otel.exporter.protocol=http/protobuf",
                       "otel.exporter.endpoint=${ENV:OTEL_EXPORTER_OTLP_ENDPOINT}/v1/traces"]
        return {
            "/etc/trino/config.properties": "\n".join(config) + "\n",
            "/etc/trino/node.properties": "node.environment=stroppy\nnode.id=%s\nnode.data-dir=/data/trino\n" % m.name,
            "/etc/trino/jvm.config": "\n".join([
                "-server", "-Xmx%dG" % heap(m), "-XX:+UseG1GC", "-XX:G1HeapRegionSize=32M", "-XX:+ExplicitGCInvokesConcurrent",
                "-XX:+ExitOnOutOfMemoryError", "-XX:-OmitStackTraceInFastThrow", "-XX:ReservedCodeCacheSize=512M",
                "-XX:PerMethodRecompilationCutoff=10000", "-XX:PerBytecodeRecompilationCutoff=10000", "--add-modules=jdk.incubator.vector",
                "-Djdk.attach.allowAttachSelf=true", "-Djdk.nio.maxCachedBufferSize=2000000", "-Dfile.encoding=UTF-8", ""]),
            # Every node holds the same file; the coordinator alone asks the catalog.
            "/etc/trino/catalog/iceberg.properties": "\n".join([
                "connector.name=iceberg", "iceberg.catalog.type=rest", "iceberg.rest-catalog.uri=" + address_of(catalog),
                "iceberg.rest-catalog.warehouse=" + catalog.warehouse.name, "iceberg.parquet-footer-cache.type=memory", "fs.s3.enabled=true",
                "s3.endpoint=http://127.0.0.1:%d" % s3.port,
                "s3.region=" + access.region, "s3.path-style-access=true", "s3.aws-access-key=" + access.key, "s3.aws-secret-key=" + access.secret] + _rights(catalog.warehouse) + [""]),
        }

    def node(name, where, leads, after):
        return service(
            name, on = where, image = "trinodb/trino:" + VERSION, ports = [PORT], files = lambda m: files(m, leads), restart = "always", ulimits = {"nofile": 1048576},
            after = after, ready = ["/usr/lib/trino/bin/health-check"],
            # Trino answers its metrics to a named user only.
            scrape = "%s@:%d/metrics" % (_user, PORT),
        )

    server = node(key, lead, True, [catalog.ready, catalog.service, s3.at(head).service])
    worker = node(key + "_worker", on, False, [server, s3.at(on).service])
    workers = product(worker, PORT, protocol = "http", on = on, cluster = struct(port = PORT, label = "exchange"), talks = [to(s3.at(on), label = "data", local = True)])
    return product(
        server, PORT, protocol = "http", on = head, items = workers.items,
        talks = [to(workers, label = "parts of the queries"), to(catalog, label = "table metadata", local = True), to(s3.at(head), label = "table metadata", local = True)],
    )

def url(host, schema, catalog = "iceberg"):
    return "http://%s@%s:%d?catalog=%s&schema=%s" % (_user, host, PORT, catalog, schema)
