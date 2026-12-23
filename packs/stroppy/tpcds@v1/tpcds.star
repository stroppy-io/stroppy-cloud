# TPC-DS over stroppy: a load into Iceberg and the benchmark sequence. The
# test takes what it wants of them.
load("@test", "input", "measure", "rule")
load("stroppy/stroppy@v1", "bounded", "part", "query_seconds", "stroppy")

fields = struct(
    scale_factor = input.float("scale_factor", min = 0.01, max = 30000, default = 10, facet = "scale"),
    streams = input.int("streams", min = 4, max = 64, default = 4, facet = "workload", rules = [rule("this % 2 == 0", "streams_even")]),
    # The power, throughput and maintenance phases, or every query once.
    whole = input.bool("whole", default = True, facet = "workload"),
)
# The value is stroppy's report's only; the series is the live rate it stands on.
qphds = measure("qphds", unit = "QphDS", better = "higher")
pass_seconds = measure("pass_seconds", unit = "s", better = "lower")
write_seconds = measure("write_seconds", unit = "s", better = "lower")
loaded_bytes = measure("loaded_bytes", unit = "bytes", better = "higher")
power_seconds = measure("power_seconds", unit = "s", better = "lower")
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")
maintenance_seconds = measure("maintenance_seconds", unit = "s", better = "lower")

def load_iceberg(ctx, on, catalog_url, warehouse, s3_url, access, scale, step, workers = 16, file_rows = 2000000):
    """The 24 tables as Parquet into the storage, committed to the catalog.
    file_rows: the rows of one file. stroppy's own 65536 make files of a few
    megabytes, and an engine then waits for requests, not for data. Answers
    struct(report, values)."""
    report = stroppy(ctx, on, "tpcds/s3", ["--catalog-uri", catalog_url, "--warehouse", warehouse, "--s3-endpoint", s3_url,
                                          "--scale-factor", str(scale), "--load-workers", str(workers), "--file-rows", str(file_rows)], step, env = access.env)
    data = part(report, "tpcds.s3_load")
    return struct(report = report, values = {write_seconds: data["write_seconds"], loaded_bytes: data["total_bytes"]} if data else {})

def sequence(ctx, on, url, client, scale, streams, query_timeout, step):
    """Power, throughput, maintenance, throughput, maintenance on data that
    is there. Answers struct(report, values)."""
    report = stroppy(ctx, on, "tpcds", ["--scale-factor", str(scale), "--benchmark=true", "--streams", str(streams), "--refresh-set", "1"] + bounded(query_timeout), step, client, url)
    data = part(report, "tpcds.benchmark")
    return struct(report = report, values = {
        power_seconds: data["t_pt"] * 3600.0, throughput_seconds: data["t_tt"] * 3600.0, maintenance_seconds: data["t_dm"] * 3600.0,
    } if data else {})

def benchmark(ctx, on, url, client, scale, streams, query_timeout, step, dialect = None, workers = 16):
    """In a database that keeps its own tables: the load and the sequence, one
    invocation. dialect: the product's DIALECT, when it has one."""
    return stroppy(ctx, on, "tpcds", [
        "--scale-factor", str(scale), "--benchmark=true", "--streams", str(streams), "--refresh-set", "1", "--load-workers", str(workers)] + bounded(query_timeout) + (
        ["--sql-dialect", dialect] if dialect else []), step, client, url, streams if streams > workers else workers)

def one_pass(ctx, on, url, client, scale, query_timeout, step, dialect = None, workers = 16):
    """The load and every query once."""
    return stroppy(ctx, on, "tpcds", [
        "--scale-factor", str(scale), "--mode", "queries", "--load-workers", str(workers)] + bounded(query_timeout) + (["--sql-dialect", dialect] if dialect else []), step,
                   client, url, workers)

def values(report):
    """What benchmark(...) or one_pass(...) yields."""
    data = part(report, "tpcds.benchmark")
    if data == None:
        spent = query_seconds(report, "tpcds_query_")
        return {pass_seconds: spent} if spent > 0 else {}
    out = {power_seconds: data["t_pt"] * 3600.0, throughput_seconds: data["t_tt"] * 3600.0, maintenance_seconds: data["t_dm"] * 3600.0}
    if data.get("sequence_valid"):
        out[qphds] = data["qphds_at_sf"]
    return out
