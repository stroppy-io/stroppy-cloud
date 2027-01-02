# Impala: a coordinator on a machine of its own, which also keeps the cluster's
# state and its catalogue, and executors over a role: one coordinator serves
# ten of them and more. Its catalog, its storage and its metastore are handed
# to it.
load("@stand", "host", "service")
load("@test", "pick")
load("stroppy/hive-metastore@v1", "site")
load("stroppy/iceberg@v1", "address_of")
load("stroppy/s3@v1", "hadoop_xml", "s3a_site")
load("stroppy/std@v1", "product", "to")

VERSION = "4.5.3"
PORT = 21050
# The database of TPC-DS, and the names stroppy calls the catalog by: one for
# each of its benchmarks.
DATABASE = "tpcds_iceberg"
_catalogs = ["tpcds_rest", "tpch_rest"]
# One image holds every daemon.
_image = "apache/impala:" + VERSION + "-impalad_coord_exec"
_conf, _bin = "/opt/impala/conf/", "/opt/impala/bin/"
_scratch = "/scratch"
_entry = [_bin + "daemon_entrypoint.sh"]
_web, _state_web, _catalog_web = 25000, 25010, 25020
_peers, _state, _catalog_port, _state_reader, _catalog_reader = 27000, 24000, 26000, 23000, 23020

client = struct(driver = "impala", pool = None, options = {})

# What the Metrics tab of a run watches on it.
metrics = [
    pick("impala_queries", expr = 'sum by ("graphene.agent") (rate(impala_server_num_queries[1m]))'),
    pick("impala_latency", expr = 'max(impala_server_query_durations_ms{quantile="0.95"})'),
    pick("impala_reads", expr = 'sum by ("graphene.agent") (rate(impala_server_io_mgr_bytes_read[1m]))'),
    pick("impala_running", expr = 'sum by ("graphene.agent") (impala_server_num_fragments_in_flight)'),
    pick("impala_memory", expr = 'sum by ("graphene.agent") (impala_memory_rss)'),
    pick("impala_spilled", expr = "sum(rate(impala_server_num_queries_spilled[5m]))"),
    pick("impala_queue", expr = "sum(impala_admission_controller_local_num_queued_root_default)"),
    pick("impala_nodes", expr = "max(impala_statestore_live_backends)"),
    pick("impala_gc", expr = 'sum by ("graphene.agent") (rate(impala_jvm_gc_time_millis[1m]))'),
]

def _healthy(port):
    """A daemon answers 200 once it has joined the cluster."""
    return ["CMD", "bash", "-ec", "exec 3<>/dev/tcp/127.0.0.1/%d; printf 'GET /healthz HTTP/1.0\\r\\n\\r\\n' >&3; grep -q ' 200 ' <&3" % port]

def _least(a, b):
    return a if a < b else b

def _most(a, b):
    return a if a > b else b

def impala(head, on, scratch, catalog, s3, access, metastore, bucket, key = "impala", catalog_heap_gb = 2, queries = 1):
    """head: a role of one machine that plans the queries and hands out the
    results. on: a role, the executors. scratch: the key of their disk, mounted
    at /<key>, for sorts and joins that outgrow the memory. catalog: as the
    head sees it. s3: doors(...) to the storage on both roles. metastore: a
    hive-metastore on the head. bucket: where the tables of its own lie.
    queries: how many run at once.
    Each may take its share of an executor, and one that does not fit waits:
    without it a query reserves nearly the whole node and the next one fails."""
    lead = head.first()
    # What stands beside the daemon: Impala's own catalogue and state, the metastore.
    beside_gb = catalog_heap_gb + 4

    def files(m):
        rest = {
            "type": "rest", "uri": address_of(catalog), "warehouse": catalog.warehouse.name, "io-impl": "org.apache.iceberg.aws.s3.S3FileIO",
            "s3.endpoint": "http://127.0.0.1:%d" % s3.port, "s3.path-style-access": "true", "s3.region": access.region,
        }
        for name, value in [("credential", catalog.warehouse.credential), ("scope", catalog.warehouse.scope)]:
            if value:
                rest[name] = value
        return {
            # A daemon does not start over a local default file system.
            _conf + "core-site.xml": hadoop_xml(dict(s3a_site(s3.port), **{"fs.defaultFS": "s3a://" + bucket})),
            _conf + "hive-site.xml": hadoop_xml(dict(site(metastore.service.on(metastore.on).ip, bucket),
                                                     **{"iceberg.catalog.%s.%s" % (one, name): value for one in _catalogs for name, value in rest.items()})),
        }

    def daemon(name, flags):
        """The image's own command names hosts of its Compose file: ours names machines."""
        return [_bin + name, "-log_dir=/opt/impala/logs", "-redirect_stdout_stderr=false", "-logtostderr", "-v=1"] + flags

    def env(heap_gb):
        return dict(access.env, JAVA_TOOL_OPTIONS = "-Xmx%dg" % heap_gb, HADOOP_CONF_DIR = _conf.removesuffix("/"))

    def heap(m, leads):
        """Java plans the queries on the head; an executor opens files with it."""
        return _least(16 if leads else 4, int(m.hardware.ram_gb) // 8)

    def limit(m, leads):
        return (int(m.hardware.ram_gb) - (beside_gb if leads else 0)) * 9 // 10

    def threads(m):
        return _least(32, int(m.hardware.cpu) // 2)

    def example(m):
        """An executor: the head sets limits and threads for them."""
        workers = worker.on(on).instances()
        return workers[0].machine if workers else m

    def pool(m):
        """What the queries of a node share. The largest ones do not start
        without 1.6 GB for every thread, whatever the share and the scale."""
        one = example(m)
        whole = (limit(one, False) - heap(one, False)) * 1024
        share = _least(whole, _most(whole // queries, threads(one) * 2048))
        return {
            _conf + "fair-scheduler.xml": "\n".join([
                '<?xml version="1.0" encoding="UTF-8"?>', "<allocations>", '  <queue name="root"><queue name="default">',
                "    <maxResources>%d mb, 0 vcores</maxResources>" % (whole * on.count + (limit(m, True) - heap(m, True)) * 1024), "  </queue></queue>",
                '  <queuePlacementPolicy><rule name="default"/></queuePlacementPolicy>', "</allocations>", ""]),
            _conf + "llama-site.xml": hadoop_xml({
                "impala.admission-control.max-query-mem-limit.root.default": share << 20,
                "impala.admission-control.min-query-mem-limit.root.default": 1 << 30,
                # As long as the query itself may take; a minute is the default.
                "impala.admission-control.pool-queue-timeout-ms.root.default": 86400000,
            }),
        }

    def work(m, leads):
        # A Java heap for the planner, inside the limit; parts of one query on
        # half of the threads, which is the machine's physical cores.
        return daemon("impalad", [
            "-hostname=" + m.ip, "-state_store_host=%s" % state.on(lead).ip, "-catalog_service_host=%s" % names.on(lead).ip,
            "-is_executor=false" if leads else "-is_coordinator=false",
            "-use_local_catalog=true", "-mem_limit_includes_jvm=true",
            "-mem_limit=%dgb" % limit(m, leads), "-scratch_dirs=" + ("/tmp:15G" if leads else _scratch),
            # The cloud reports its volumes as spinning, which get one thread; a solid-state disk gets eight.
            "-num_io_threads_per_rotational_disk=8",
        ] + ([
            "-mt_dop_auto_fallback=true", "-fair_scheduler_allocation_path=" + _conf + "fair-scheduler.xml", "-llama_site_path=" + _conf + "llama-site.xml",
            "-default_query_options=default_file_format=parquet,default_transactional_type=insert_only,mt_dop=%d" % threads(example(m)),
        ] if leads else []))

    state = service(
        key + "_statestore", on = lead, image = _image, entrypoint = _entry, cmd = lambda m: daemon("statestored", ["-hostname=" + m.ip]), ports = [_state, _state_web],
        restart = "always", ready = _healthy(_state_web), scrape = ":%d/metrics_prometheus" % _state_web,
    )
    names = service(
        key + "_catalog", on = lead, image = _image, entrypoint = _entry, ports = [_catalog_port, _catalog_web, _catalog_reader], restart = "always",
        cmd = lambda m: daemon("catalogd", [
            "-hostname=" + m.ip, "-state_store_host=" + m.ip, "-catalog_topic_mode=minimal", "-hms_event_polling_interval_s=1",
            "-invalidate_tables_on_memory_pressure=true", "-invalidate_tables_timeout_s=999999"]),
        after = [state, metastore.service, catalog.ready], env = env(catalog_heap_gb), files = files, ready = _healthy(_catalog_web),
        scrape = ":%d/metrics_prometheus" % _catalog_web,
    )

    def node(name, where, leads, after):
        return service(
            name, on = where, image = _image, entrypoint = _entry, cmd = lambda m: work(m, leads), ports = [PORT, _peers, _web, _state_reader] if leads else [_peers, _web, _state_reader],
            restart = "always", ulimits = {"nofile": 1048576}, after = after, env = lambda m: env(heap(m, leads)),
            files = lambda m: files(m) | (pool(m) if leads else {}), ready = _healthy(_web), scrape = ":%d/metrics_prometheus" % _web,
            mounts = {} if leads else {_scratch: scratch + "/impala"},
        )

    worker = node(key + "_worker", on, False, [names, s3.at(on).service])
    # Ready last: a query finds every executor in place.
    server = node(key, lead, True, [worker, catalog.service])
    seen = to(catalog, label = "table metadata", local = True)
    keeper = product(state, _state)
    memory = product(names, _catalog_port, talks = [to(keeper, label = "cluster state", local = True), to(metastore, label = "table names", local = True), seen])
    # The image runs as impala (1000).
    owned = host.dir("/%s/stroppy/impala" % scratch, mode = "0750", owner = "1000:1000", on = on)
    workers = product(worker, _peers, on = on, items = [owned], cluster = struct(port = _peers, label = "exchange"), talks = [to(keeper, label = "cluster state"), to(s3.at(on), label = "data", local = True)])
    return product(
        server, PORT, items = keeper.items + memory.items + workers.items, on = head,
        talks = [to(workers, label = "parts of the queries"), to(keeper, label = "cluster state", local = True), to(memory, label = "table definitions", local = True), seen,
                 to(s3.at(head), label = "table metadata", local = True)],
    )

def url(host, database = DATABASE):
    return "impala://%s:%d/%s?auth=NOSASL" % (host, PORT, database)
