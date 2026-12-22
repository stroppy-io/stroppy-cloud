# One LakeHouse, five storages: the same TPC-DS on Trino over Iceberg, the S3
# storage chosen at launch. Everything else is held alike, so what differs
# is the storage.
load("@stand", "disk", "role")
load("@test", "file", "hw_class", "input", "rank", "step", "test")
load("@ui", "grid", "pages", "section", "stat")
load("stroppy/std@v1/ceph.star", "ceph")
load("stroppy/std@v1/garage.star", "garage")
load("stroppy/std@v1/haproxy.star", "haproxy")
load("stroppy/std@v1/lakekeeper.star", "catalog_url", "lakekeeper")
load("stroppy/std@v1/minio.star", "minio")
load("stroppy/std@v1/postgres.star", "postgres")
load("stroppy/std@v1/product.star", "assemble", "to")
load("stroppy/std@v1/ranger.star", "ranger")
load("stroppy/std@v1/s3.star", s3_access = "access")
load("stroppy/std@v1/s3r.star", "s3r")
load("stroppy/std@v1/seaweedfs.star", "seaweedfs")
load("stroppy/std@v1/stroppy.star", "progress_of", stroppy_failures = "failures")
load("stroppy/std@v1/tpcds.star", "load_iceberg", "loaded_bytes", "maintenance_seconds", "power_seconds", "sequence",
     "throughput_seconds", "write_seconds", tpcds_fields = "fields")
load("stroppy/std@v1/trino.star", "trino", trino_url = "url")

S3 = 9000
DISKS = ["d1", "d2", "d3", "d4"]

STORAGES = {"ceph": ceph, "garage": garage, "minio": minio, "s3r": s3r, "seaweedfs": seaweedfs}
storage = input.choice("storage", sorted(STORAGES.keys()), default = "minio", facet = "system")

def stand(i, env):
    nodes   = role("storage", count = 4, disks = [disk(d, need = 93, cls = "nonreplicated", mount = "/" + d) for d in DISKS])
    engine  = role("engine", count = 3)
    runner  = role("runner", generator = True)
    head    = engine.first()                      # the catalog, its database and Ranger share the first engine machine

    objects = STORAGES[i.storage](on = nodes, disks = DISKS, buckets = ["warehouse"])
    # Every client reaches the storage through a balancer of its own: no
    # storage is measured through one node's network.
    near    = haproxy(on = engine, target = objects, port = S3, key = "s3_engine", check = objects.healthy)
    loader  = haproxy(on = runner, target = objects, port = S3, key = "s3_runner", check = objects.healthy)

    db      = postgres(on = head, databases = ["lakekeeper"])
    catalog = lakekeeper(on = head, db = db, s3 = near, access = s3_access, bucket = "warehouse")
    rights  = ranger(on = head, db = db)
    sql     = trino(on = engine, catalog = catalog, s3 = near, access = s3_access, authz = rights)

    return assemble([nodes, engine, runner], [objects, near, loader, db, catalog, rights, sql], generator = runner,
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

tpcds_trino_s3 = test(
    "tpcds_trino_s3",
    inputs = [storage, tpcds_fields.scale_factor, tpcds_fields.streams],
    stand = stand, run = run, steps = [fill, work],
    measures = [write_seconds, loaded_bytes, power_seconds, throughput_seconds, maintenance_seconds], score = power_seconds,
    ranks = [rank("power", power_seconds, aggregate = "best", compare_by = [tpcds_fields.scale_factor, tpcds_fields.streams], partition = [hw_class()])],
    files = [fill_report, work_report], failures = stroppy_failures,
    pages = pages(results = section("results", grid(stat(power_seconds.value()), stat(throughput_seconds.value()),
                                                    stat(maintenance_seconds.value()), stat(write_seconds.value())))),
)
