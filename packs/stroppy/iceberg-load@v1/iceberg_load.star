# stroppy's own load into Iceberg: the tables of a benchmark as Parquet in the
# storage, committed to the catalog. The engine that asks them comes after.
load("@test", "measure")
load("stroppy/iceberg@v1", "address")
load("stroppy/stroppy@v1", "part", "stroppy")

# Where a benchmark finds the report of the load.
_proof = "/stroppy/load.json"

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

def load_iceberg(ctx, on, benchmark, warehouse, host, s3_url, access, scale, step, file_rows = 2000000, verify = False):
    """The tables of `benchmark`, tpcds or tpch, into the storage and the
    catalog of `warehouse` at `host`, in the namespace of its name. A catalog
    that asks for a credential has to be at 127.0.0.1: stroppy sends none over
    a network without TLS. file_rows: the rows of one file. stroppy's own 65536
    make files of a few megabytes, and an engine then waits for requests, not
    for data. verify: reads every table back and counts its rows, in one
    thread, an hour at 100 GB. Only a benchmark that counts the load into its
    score asks for it (tpcds.scored); the statistics gathered next show an
    empty table too. Answers struct(report, values, proof): proof is what a
    benchmark needs to take these tables for a fresh load."""
    rights = ["--catalog-credential", warehouse.credential] if warehouse.credential else []
    if warehouse.scope:
        rights += ["--catalog-scope", warehouse.scope]
    place = ["--catalog-uri", address(host, warehouse), "--warehouse", warehouse.location, "--catalog-warehouse", warehouse.name] + rights + ["--s3-endpoint", s3_url]
    report = stroppy(ctx, on, benchmark + "/s3", place + [
        "--scale-factor", str(scale), "--load-workers", str(writers(on)), "--file-rows", str(file_rows)], step, skip = [] if verify else ["verify"], env = access.env)
    data = part(report, benchmark + ".s3_load")
    # As stroppy wrote it: the benchmark compares its numbers to the last digit.
    proof = struct(args = place + ["--load-report", _proof], files = {_proof: ctx.file.read(on, report.path).text}, env = access.env)
    return struct(report = report, proof = proof, values = {write_seconds: data["write_seconds"], loaded_bytes: data["total_bytes"]} if data else {})
