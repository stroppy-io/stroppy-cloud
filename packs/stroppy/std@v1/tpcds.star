# TPC-DS over stroppy: a load into Iceberg and the benchmark sequence. The
# test takes what it wants of them.
load("@test", "input", "measure", "rule")
load("stroppy.star", "part", "stroppy")

fields = struct(
    scale_factor = input.float("scale_factor", min = 0.01, max = 3000, default = 10, facet = "scale"),
    streams = input.int("streams", min = 4, max = 64, default = 4, facet = "workload", rules = [rule("this % 2 == 0", "streams_even")]),
)
write_seconds = measure("write_seconds", unit = "s", better = "lower")
loaded_bytes = measure("loaded_bytes", unit = "bytes", better = "higher")
power_seconds = measure("power_seconds", unit = "s", better = "lower")
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")
maintenance_seconds = measure("maintenance_seconds", unit = "s", better = "lower")

def load_iceberg(ctx, on, catalog_url, warehouse, s3_url, access, scale, step):
    """The 24 tables as Parquet into the storage, committed to the catalog.
    Answers struct(report, values)."""
    report = stroppy(ctx, on, "tpcds/s3", ["--catalog-uri", catalog_url, "--warehouse", warehouse, "--s3-endpoint", s3_url,
                                          "--scale-factor", str(scale)], step, env = access.env)
    data = part(report, "tpcds.s3_load")
    return struct(report = report, values = {write_seconds: data["write_seconds"], loaded_bytes: data["total_bytes"]} if data else {})

def sequence(ctx, on, url, driver, scale, streams, step):
    """Power, throughput, maintenance, throughput, maintenance on data that
    is there. Answers struct(report, values)."""
    report = stroppy(ctx, on, "tpcds", ["-d", driver, "-D", "url=" + url, "--scale-factor", str(scale),
                                        "--benchmark=true", "--streams", str(streams), "--refresh-set", "1"], step)
    data = part(report, "tpcds.benchmark")
    return struct(report = report, values = {
        power_seconds: data["t_pt"] * 3600.0, throughput_seconds: data["t_tt"] * 3600.0, maintenance_seconds: data["t_dm"] * 3600.0,
    } if data else {})
