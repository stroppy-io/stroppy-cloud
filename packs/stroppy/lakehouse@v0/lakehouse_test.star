load("@testing", "t")
load("stroppy/s3@v0/s3.star", "PORT")
load("lakehouse.star", "CATALOG_METRICS_PORT", "CATALOG_PORT", "ranger_files", "trino_files", "warehouse_body", "WAREHOUSE")

_node = struct(name = "engine-2", ip = "10.0.0.6")

def test_the_warehouse_is_named_by_its_location():
    body = json.decode(warehouse_body())
    t.eq(body["warehouse-name"], WAREHOUSE)
    t.eq(WAREHOUSE.startswith("s3://"), True)
    t.eq(body["storage-profile"]["remote-signing-enabled"], False)
    t.eq(body["storage-profile"]["sts-enabled"], False)
    t.eq(body["storage-profile"]["endpoint"], "http://127.0.0.1:9000")

def test_a_worker_finds_the_coordinator_and_the_local_storage():
    files = trino_files(_node, "10.0.0.5", "10.0.0.5", 100)
    config = files["/etc/trino/config.properties"]
    t.eq("coordinator=false" in config, True)
    t.eq("discovery.uri=http://10.0.0.5:8080" in config, True)
    t.eq("query.max-memory-per-node=40GB" in config, True)
    t.eq("query.max-memory=120GB" in config, True)
    t.eq("-Xmx100G" in files["/etc/trino/jvm.config"], True)
    iceberg = files["/etc/trino/catalog/iceberg.properties"]
    t.eq("iceberg.rest-catalog.uri=http://10.0.0.5:8181/catalog" in iceberg, True)
    t.eq("s3.endpoint=http://127.0.0.1:9000" in iceberg, True)

def test_the_coordinator_works_too():
    files = trino_files(struct(name = "engine-1", ip = "10.0.0.5"), "10.0.0.5", "10.0.0.5", 100)
    t.eq("node-scheduler.include-coordinator=true" in files["/etc/trino/config.properties"], True)

def test_the_coordinator_reads_large_dynamic_filters():
    # The coordinator pulls a join's dynamic filter domains from the workers
    # through its scheduler client; past the 16 MB default the query fails
    # (Garage SF 10, throughput_2: "Buffering capacity 16777216 exceeded").
    # The scheduler client exists on the coordinator only, and Trino refuses
    # to start with a property nothing reads.
    limit = "scheduler.http-client.max-response-content-length=256MB"
    coordinator = trino_files(struct(name = "engine-1", ip = "10.0.0.5"), "10.0.0.5", "10.0.0.5", 100)
    t.eq(limit in coordinator["/etc/trino/config.properties"], True)
    t.eq(limit in trino_files(_node, "10.0.0.5", "10.0.0.5", 100)["/etc/trino/config.properties"], False)

def test_the_catalog_leaves_the_balancer_port_free():
    # Containers share the machine's network with the storage balancer.
    t.eq(CATALOG_METRICS_PORT != PORT, True)
    # Nor the platform's node exporter's, on every machine.
    t.eq(CATALOG_METRICS_PORT != 9100, True)
    t.eq(CATALOG_PORT != PORT, True)

def test_trino_asks_ranger_on_the_first_engine_node():
    files = ranger_files("10.0.0.5")
    t.eq("access-control.name=ranger" in files["/etc/trino/access-control.properties"], True)
    security = files["/etc/trino/ranger-trino-security.xml"]
    t.eq("<value>http://10.0.0.5:6080</value>" in security, True)
    t.eq("ranger.plugin.trino.policy.rest.client.username" in security, True)
