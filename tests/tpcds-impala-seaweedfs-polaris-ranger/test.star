# TPC-DS on Impala over Iceberg tables in SeaweedFS; the catalog is Polaris with
# Ranger deciding who may do what.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "rank", "step", "test")
load("@ui", "chart", "grid", "pages", "section", "stat")
load("stroppy/execute-sql@v1", "execute_once", "statement_failed")
load("stroppy/haproxy@v1", "haproxy", haproxy_metrics = "metrics")
load("stroppy/hive-metastore@v1", "metastore", metastore_metrics = "metrics")
load("stroppy/iceberg-load@v1", "load_iceberg", "loaded_bytes", "statistics", "write_seconds")
load("stroppy/impala@v1", "DATABASE", "client", "impala", "url", ENGINE = "VERSION", engine_metrics = "metrics")
load("stroppy/polaris@v1", "ROOT", "polaris", "warehouse", CATALOG = "VERSION", catalog_metrics = "metrics")
load("stroppy/postgres@v1", "modest", "postgres", postgres_metrics = "metrics")
load("stroppy/ranger@v1", "ranger", RANGER = "VERSION", ranger_metrics = "metrics")
load("stroppy/s3@v1", "access")
load("stroppy/seaweedfs@v1", "seaweedfs", STORAGE = "VERSION", storage_metrics = "metrics")
load("stroppy/std@v1", "assemble", "database_host", "to")
load("stroppy/stroppy@v1", "progress_of", "queries_per_hour", "query_metrics", stroppy_failures = "failures", stroppy_fields = "fields")
load("stroppy/tpcds@v1", "TABLES", "attach", "maintenance_seconds", "on_loaded", "pass_seconds", "power_seconds", "qphds", "scored", "throughput_seconds", "values",
     tpcds_fields = "fields")

S3 = 9000
DISKS = ["d1", "d2", "d3", "d4"]
WAREHOUSE = warehouse("warehouse", scheme = "s3a")

def stand(i, env):
    # What the tables take on sixteen disks, twice when Impala changes copies of its own, and room for the updates.
    nodes  = role("storage", count = 4, disks = [disk(d, need = i.scale_factor * 2 * (2 if i.whole else 1) / 16 + 20, cls = "ssd", mount = "/" + d, fs = "xfs") for d in DISKS])
    engine = role("engine", count = 3)
    runner = role("runner", generator = True)
    head   = engine.first()  # shares its machine with the catalog and what the catalog needs

    names   = postgres(on = nodes.first(), key = "filer_db", data = "d1", databases = ["seaweedfs"], clients = 250, settings = modest)
    objects = seaweedfs(on = nodes, disks = DISKS, db = names, buckets = [WAREHOUSE.bucket])
    # Every client reaches the storage through a balancer of its own: no
    # storage is measured through one node's network.
    near    = haproxy(on = engine, target = objects, port = S3, key = "s3_engine", check = objects.healthy)
    loader  = haproxy(on = runner, target = objects, port = S3, key = "s3_runner", check = objects.healthy)

    db      = postgres(on = head, databases = ["polaris"], settings = modest)
    rights  = ranger(on = head, db = db, kind = "polaris", user = ROOT)
    catalog = polaris(on = head, db = db, s3 = near, access = access, warehouse = WAREHOUSE, authz = rights)
    # stroppy gives its credential to an address of its own machine only.
    door    = haproxy(on = runner, target = catalog, port = WAREHOUSE.port, key = "catalog_runner", check = catalog.healthy, metrics_port = 8406)
    hms     = metastore(on = head, s3 = near, bucket = WAREHOUSE.bucket)
    sql     = impala(on = engine, catalog = catalog, s3 = near, access = access, metastore = hms, bucket = WAREHOUSE.bucket, beside_gb = 11, queries = i.streams if i.whole else 1)

    return assemble([nodes, engine, runner], [names, objects, near, loader, db, rights, catalog, door, hms, sql], generator = runner,
                    talks = [to(sql, label = "queries"), to(door, label = "commits", local = True), to(loader, label = "parquet files and updates", local = True)],
                    extra = database_host(on = nodes, thp = "madvise", sysctl = {"vm.max_map_count": 524288, "net.core.somaxconn": 16384,
                                                                                 "net.ipv4.tcp_slow_start_after_idle": 0}) +
                            database_host(on = engine, thp = "madvise"))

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
    "stroppy/tpcds-impala-seaweedfs-polaris-ranger", "1.0.19",
    inputs = [tpcds_fields.scale_factor, tpcds_fields.streams, tpcds_fields.whole, stroppy_fields.query_timeout],
    stand = stand, run = run, steps = [fill, gather, work],
    measures = [qphds, queries_per_hour, power_seconds, throughput_seconds, maintenance_seconds, pass_seconds, write_seconds, loaded_bytes], score = [qphds, power_seconds, pass_seconds],
    system = lambda i: {"Impala": ENGINE, "SeaweedFS": STORAGE, "Polaris": CATALOG, "Ranger": RANGER},
    ranks = [rank("best", qphds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()]),
             rank("pass", pass_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor], partition = [hw_class()])],
    metrics = query_metrics + engine_metrics + storage_metrics + catalog_metrics + ranger_metrics + metastore_metrics + postgres_metrics + haproxy_metrics,
    files = [fill_report, work_report], failures = stroppy_failures + [statement_failed],
    pages = pages(results = section("results", grid(stat(qphds.value()), stat(power_seconds.value()), stat(throughput_seconds.value()), stat(maintenance_seconds.value()),
                                                    stat(pass_seconds.value()), stat(write_seconds.value())), chart(queries_per_hour.series()))),
)
