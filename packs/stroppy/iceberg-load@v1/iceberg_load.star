# stroppy's own load into Iceberg: the tables of a benchmark as Parquet in the
# storage, committed to the catalog. The engine that asks them comes after.
load("@test", "measure")
load("stroppy/iceberg@v1", "address")
load("stroppy/stroppy@v1", "part", "stroppy")

write_seconds = measure("write_seconds", unit = "s", better = "lower")
loaded_bytes = measure("loaded_bytes", unit = "bytes", better = "higher")

def statistics(command, tables):
    """What gathers statistics of every table, name -> SQL: the planner of an
    engine over Iceberg knows only the sizes of the files without them."""
    return {table: "%s %s" % (command, table) for table in tables}

def writers(m):
    """How many files machine `m` writes at once. Making Parquet is all
    processor, so one for a vCPU; each keeps a million rows in memory until
    they are written, up to half a gigabyte of the widest table, so 2 GB of
    RAM for each leave room for the rest of the machine."""
    return sorted([int(m.hardware.cpu), int(m.hardware.ram_gb) // 2])[0] or 1

def load_iceberg(ctx, on, benchmark, warehouse, host, s3_url, access, scale, step, file_rows = 2000000):
    """The tables of `benchmark`, tpcds or tpch, into the storage and the
    catalog of `warehouse` at `host`, in the namespace of its name. A catalog
    that asks for a credential has to be at 127.0.0.1: stroppy sends none over
    a network without TLS. file_rows: the rows of one file. stroppy's own 65536
    make files of a few megabytes, and an engine then waits for requests, not
    for data. stroppy's `verify` is skipped: it reads every table back in one
    thread, an hour at 100 GB, to see that none is empty, and the statistics
    gathered next show that too. Answers struct(report, values)."""
    rights = ["--catalog-credential", warehouse.credential] if warehouse.credential else []
    if warehouse.scope:
        rights += ["--catalog-scope", warehouse.scope]
    report = stroppy(ctx, on, benchmark + "/s3", ["--catalog-uri", address(host, warehouse), "--warehouse", warehouse.location, "--catalog-warehouse", warehouse.name] + rights + [
        "--s3-endpoint", s3_url, "--scale-factor", str(scale), "--load-workers", str(writers(on)), "--file-rows", str(file_rows)], step, skip = ["verify"], env = access.env)
    data = part(report, benchmark + ".s3_load")
    return struct(report = report, values = {write_seconds: data["write_seconds"], loaded_bytes: data["total_bytes"]} if data else {})
