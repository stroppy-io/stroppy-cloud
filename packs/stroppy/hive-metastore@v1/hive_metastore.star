# Hive Metastore: where Impala keeps the names of its tables. Its own tables
# are few, one line for each of the benchmark's, and no query waits for them:
# they stay in the Derby its image starts with.
load("@stand", "service")
load("@test", "pick")
load("stroppy/s3@v1", "hadoop_xml", "s3a_site")
load("stroppy/std@v1", "product", "to")

PORT = 9083
_jmx, _exporter = 9010, 9404
_image = "registry.stroppy.io/stroppy-io/impala-hms:4.5.3"
_rules = "/etc/stroppy/jmx.yml"

# What the Metrics tab of a run watches on it.
metrics = [
    pick("hms_calls", expr = 'sum(rate({__name__=~"hms_api_.*_count"}[1m]))'),
    pick("hms_get_table", expr = "max(hms_api_get_table_99thpercentile)"),
    pick("hms_heap", expr = "sum(hms_memory_heap_used_value)"),
]

def site(ip, bucket):
    """What the metastore and those who read it have alike."""
    return {
        "hive.metastore.uris": "thrift://%s:%d" % (ip, PORT), "hive.metastore.dml.events": "true", "hive.metastore.event.db.notification.api.auth": "false",
        # Every machine sees the storage, and none sees another's disk.
        "hive.metastore.warehouse.dir": "s3a://%s/impala/managed" % bucket, "hive.metastore.warehouse.external.dir": "s3a://%s/impala/external" % bucket,
        "hive.support.concurrency": "true", "hive.txn.manager": "org.apache.hadoop.hive.ql.lockmgr.DbTxnManager", "hive.stats.autogather": "false",
    }

def metastore(on, s3, bucket, key = "metastore", heap_gb = 1):
    """on: one machine. s3: the storage as this machine sees it. bucket: where
    the tables it makes itself lie."""
    jmx = " ".join(["-Dcom.sun.management.jmxremote", "-Dcom.sun.management.jmxremote.port=%d" % _jmx, "-Dcom.sun.management.jmxremote.rmi.port=%d" % _jmx,
                    "-Dcom.sun.management.jmxremote.host=127.0.0.1", "-Dcom.sun.management.jmxremote.authenticate=false",
                    "-Dcom.sun.management.jmxremote.ssl=false", "-Djava.rmi.server.hostname=127.0.0.1"])
    server = service(
        key, on = on, image = _image, ports = [PORT], cmd = ["hms"], after = [s3.service], restart = "always",
        env = {"HADOOP_HEAPSIZE": str(heap_gb * 1024), "HIVE_METASTORE_HADOOP_OPTS": jmx},
        files = lambda m: {
            "/opt/hive/conf/core-site.xml": hadoop_xml(s3a_site(s3.port)),
            "/opt/hive/conf/hive-site.xml": hadoop_xml(dict(site(m.ip, bucket), **{
                "javax.jdo.option.ConnectionDriverName": "org.apache.derby.jdbc.EmbeddedDriver",
                "javax.jdo.option.ConnectionURL": "jdbc:derby:;databaseName=/var/lib/hive/metastore/metastore_db;create=true",
                "metastore.metrics.enabled": "true", "hive.metastore.metrics.enabled": "true", "metastore.metrics.reporters": "jmx",
            })),
        },
        ready = ["CMD", "bash", "-ec", "exec 3<>/dev/tcp/127.0.0.1/%d" % PORT],
    )
    # Its numbers come out over JMX only.
    exporter = service(
        key + "_exporter", on = on, image = "bitnamilegacy/jmx-exporter:1.4.0", ports = [_exporter], after = [server], restart = "always",
        cmd = [str(_exporter), _rules], scrape = ":%d/metrics" % _exporter,
        files = {_rules: json.encode({  # JSON is YAML
            "hostPort": "127.0.0.1:%d" % _jmx, "lowercaseOutputName": True,
            "rules": [{"pattern": "metrics<name=([^,>]+)(?:, type=[^>]+)?><>(\\w+)", "name": "hms_$1_$2"}],
        })},
    )
    watch = product(exporter, _exporter, protocol = "http", talks = [struct(service = server, protocol = "tcp", port = _jmx, label = "metrics", local = True)])
    return product(server, PORT, items = watch.items, on = on, talks = [to(s3, label = "table folders", local = True)])
