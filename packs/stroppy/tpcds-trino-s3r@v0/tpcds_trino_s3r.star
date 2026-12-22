# TPC-DS on Trino over Iceberg tables in Picodata S3R. Everything the test
# decides is in this file.
load("@stand", "disk", "role")
load("@test", "file", "step", "test")
load("@ui", "grid", "pages", "section", "stat")
load("stroppy/std@v1/haproxy.star", "haproxy")
load("stroppy/std@v1/lakekeeper.star", "catalog_url", "lakekeeper", LAKEKEEPER = "VERSION")
load("stroppy/std@v1/postgres.star", "postgres")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/ranger.star", "ranger", RANGER = "VERSION")
load("stroppy/std@v1/s3.star", s3_access = "access")
load("stroppy/std@v1/s3r.star", "s3r", S3R = "VERSION")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcds.star", "load_iceberg", "loaded_bytes", "maintenance_seconds", "power_seconds", "sequence",
     "throughput_seconds", "write_seconds", tpcds_fields = "fields")
load("stroppy/std@v1/trino.star", "trino", TRINO = "VERSION", trino_url = "url")

S3 = 9000
DISKS = ["d1", "d2", "d3", "d4"]

def stand(i, env):
    storage = role("storage", count = 4, disks = [disk(d, need = 93, cls = "nonreplicated", mount = "/" + d) for d in DISKS])
    engine  = role("engine", count = 3)
    runner  = role("runner", generator = True)
    head    = engine.first()                      # the catalog, its database and Ranger share the first engine machine

    objects = s3r(on = storage, disks = DISKS, buckets = ["warehouse"])
    # Every client reaches the storage through a balancer of its own: no
    # storage is measured through one node's network.
    near    = haproxy(on = engine, target = objects, port = S3, key = "s3_engine", check = objects.healthy)
    loader  = haproxy(on = runner, target = objects, port = S3, key = "s3_runner", check = objects.healthy)

    db      = postgres(on = head, databases = ["lakekeeper"])
    catalog = lakekeeper(on = head, db = db, s3 = near, access = s3_access, bucket = "warehouse")
    rights  = ranger(on = head, db = db)
    sql     = trino(on = engine, catalog = catalog, s3 = near, access = s3_access, authz = rights)

    return assemble([storage, engine, runner], [objects, near, loader, db, catalog, rights, sql], generator = runner,
                    talks = [to(sql, label = "queries"), to(catalog, label = "commits"), to(loader, label = "parquet files", local = True)])

fill, work = step("fill", progress = progress_of("fill")), step("work", progress = progress_of("work"))
fill_report, work_report = file("fill_report"), file("work_report")

def run(ctx, i, st):
    runner = st.runner.first()

    loaded = load_iceberg(ctx, runner, catalog_url(st.catalog.first().ip), "s3://warehouse/lakehouse", "http://127.0.0.1:%d" % S3,
                          s3_access, i.scale_factor, fill)
    ctx.save(fill_report, m = runner, path = loaded.report.path)
    ctx.record(loaded.values)

    done = sequence(ctx, runner, trino_url(st.trino.first().ip, "tpcds"), "trino", i.scale_factor, i.streams, work)
    ctx.save(work_report, m = runner, path = done.report.path)
    ctx.record(done.values)

tpcds_trino_s3r = test(
    "tpcds_trino_s3r",
    inputs = [tpcds_fields.scale_factor, tpcds_fields.streams],
    stand = stand, run = run, steps = [fill, work],
    measures = [write_seconds, loaded_bytes, power_seconds, throughput_seconds, maintenance_seconds], score = power_seconds,
    system = {"Trino": TRINO, "Picodata S3R": S3R, "Lakekeeper": LAKEKEEPER, "Ranger": RANGER}, files = [fill_report, work_report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(power_seconds.value()), stat(throughput_seconds.value()),
                                                    stat(maintenance_seconds.value()), stat(write_seconds.value())))),
)
