# TPC-DS on Impala over Iceberg tables in SeaweedFS; the catalog is Polaris with
# Ranger deciding who may do what.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/etcd@v1", "etcd", etcd_metrics = "metrics")
load("stroppy/execute-sql@v1", "execute_once", "statement_failed")
load("stroppy/haproxy@v1", "doors", haproxy_metrics = "metrics")
load("stroppy/hive-metastore@v1", "metastore", metastore_metrics = "metrics")
load("stroppy/iceberg@v1", "through")
load("stroppy/iceberg-load@v1", "load_iceberg", "loaded_bytes", "statistics", "write_seconds")
load("stroppy/impala@v1", "DATABASE", "client", "impala", "url", ENGINE = "VERSION", engine_metrics = "metrics")
load("stroppy/polaris@v1", "ROOT", "polaris", "warehouse", CATALOG = "VERSION", catalog_metrics = "metrics")
load("stroppy/patroni@v1", "patroni", patroni_metrics = "metrics")
load("stroppy/postgres@v1", "modest")
load("stroppy/ranger@v1", "ranger", RANGER = "VERSION", ranger_metrics = "metrics")
load("stroppy/s3@v1", "access")
load("stroppy/seaweedfs@v1", "seaweedfs", STORAGE = "VERSION", storage_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "TABLES", "attach", "maintenance_seconds", "on_loaded", "pass_seconds", "power_seconds", "qphds", "scored", "throughput_seconds", "values",
     tpcds_fields = "fields")

S3, DB = 9000, 5000
DISKS = ["d1", "d2", "d3", "d4"]
WAREHOUSE = warehouse("warehouse", scheme = "s3a")

def stand(i, env):
    # What the tables take on twenty-four disks, twice when Impala changes copies of its own, and room for the updates.
    nodes  = role("storage", count = 6, disks = [disk(d, need = i.scale_factor * 2 * (2 if i.whole else 1) / 24 + 20, cls = "ssd", mount = "/" + d, fs = "xfs") for d in DISKS])
    # The catalog in three copies, its database in as many, and who leads it.
    meta   = role("meta", count = 3, disks = [disk("data", need = 30, cls = "ssd", mount = "/data")])
    head   = role("head")  # plans the queries, works on none
    # Sorts and joins that outgrow the memory go to a disk of the executor.
    engine = role("engine", count = 3, disks = [disk("scratch", need = i.scale_factor / 3 + 30, cls = "ssd", mount = "/scratch")])
    runner = role("runner", generator = True)

    # Whoever asks a service of several machines asks a proxy of its own: it
    # outlives any of them, and none is measured through one node's network.
    dcs     = etcd(on = meta, data = "data")
    store   = patroni(on = meta, etcd = dcs, data = "data", databases = ["polaris", "seaweedfs"], sync = 1, clients = 400, settings = modest)
    db      = doors([meta, nodes], store, port = DB, key = "db", check = store.primary, metrics_port = 8407)

    objects = seaweedfs(on = nodes, disks = DISKS, db = db.at(nodes), buckets = [WAREHOUSE.bucket])
    s3      = doors([meta, head, engine, runner], objects, port = S3, key = "s3", check = objects.healthy)

    rights  = ranger(on = meta.first(), db = db.at(meta), kind = "polaris", user = ROOT)
    kept    = polaris(on = meta, db = db.at(meta), s3 = s3.at(meta), access = access, warehouse = WAREHOUSE, authz = rights)
    asked   = doors([head, runner], kept, port = WAREHOUSE.port, key = "catalog", check = kept.healthy, metrics_port = 8406)
    catalog = through(kept, asked.at(head))
    hms     = metastore(on = head.first(), s3 = s3.at(head), bucket = WAREHOUSE.bucket)
    sql     = impala(head = head, on = engine, scratch = "scratch", catalog = catalog, s3 = s3, access = access, metastore = hms, bucket = WAREHOUSE.bucket, queries = i.streams if i.whole else 1)

    return assemble([nodes, meta, head, engine, runner], [dcs, store, db, objects, s3, rights, kept, asked, hms, sql], generator = runner,
                    talks = [to(sql, label = "queries"), to(asked.at(runner), label = "commits", local = True), to(s3.at(runner), label = "parquet files", local = True)],
                    extra = database_host(on = nodes, thp = "madvise", sysctl = {"vm.max_map_count": 524288, "net.core.somaxconn": 16384,
                                                                                 "net.ipv4.tcp_slow_start_after_idle": 0}) +
                            database_host(on = meta, huge_pages = store.huge_pages) + database_host(on = head, thp = "madvise") + database_host(on = engine, thp = "madvise"))

fill, gather, work = step("fill", progress = progress_of("fill")), step("gather"), step("work", progress = progress_of("work"))
fill_report, work_report = file("fill_report"), file("work_report")

def run(ctx, i, st):
    runner, address = st.runner.first(), url(st.impala.first().ip)

    loaded = load_iceberg(ctx, runner, "tpcds", WAREHOUSE, "127.0.0.1", "http://127.0.0.1:%d" % S3, access, i.scale_factor, fill, verify = i.whole)
    ctx.save(fill_report, m = runner, path = loaded.report.path)
    ctx.record(loaded.values)

    execute_once(ctx, runner, url(st.impala.first().ip, "default"), client, {
        "database": "CREATE DATABASE IF NOT EXISTS %s LOCATION '%s://%s/impala'" % (DATABASE, WAREHOUSE.scheme, WAREHOUSE.bucket),
    }, gather, name = "database")
    if i.whole:
        # The updates change copies it makes in this database, empty till then.
        done = scored(ctx, runner, address, client, i.scale_factor, i.streams, i.query_timeout, work, loaded,
                      env = {"STROPPY_S3_STAGING_ROOT": "s3://%s/staging" % WAREHOUSE.bucket})
    else:
        # Impala learns the tables of the catalog first.
        first = ["create_schema", "refresh_schema"]
        attach(ctx, runner, address, client, i.scale_factor, first, gather)
        execute_once(ctx, runner, address, client, statistics("COMPUTE STATS", TABLES), gather, name = "statistics")
        done = on_loaded(ctx, runner, address, client, i.scale_factor, i.query_timeout, work, skip = first)
    ctx.save(work_report, m = runner, path = done.path)
    ctx.record(values(done))

tpcds_impala_seaweedfs_polaris_ranger = test(
    "stroppy/tpcds-impala-seaweedfs-polaris-ranger", "1.0.32",
    inputs = [tpcds_fields.scale_factor, tpcds_fields.streams, tpcds_fields.whole, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [fill, gather, work],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds, write_seconds, loaded_bytes], score = [qphds, power_seconds, pass_seconds],
    system = lambda i: {"Impala": ENGINE, "SeaweedFS": STORAGE, "Polaris": CATALOG, "Ranger": RANGER},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor], partition = [hw_class()])],
    metrics = query_metrics + engine_metrics + storage_metrics + catalog_metrics + ranger_metrics + metastore_metrics + patroni_metrics + etcd_metrics + haproxy_metrics,
    files = [fill_report, work_report], failures = stroppy_failures + [statement_failed],
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()),
                                                    stat(pass_seconds.value()), stat(write_seconds.value())), chart(queries_per_hour.series()))),
)
