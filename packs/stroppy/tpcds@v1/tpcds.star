# TPC-DS over stroppy: a load into Iceberg and the benchmark sequence. The
# test takes what it wants of them.
load("@test", "input", "measure", "rule")
load("stroppy/iceberg@v1", "address")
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

TABLES = [
    "call_center", "catalog_page", "catalog_returns", "catalog_sales", "customer", "customer_address", "customer_demographics", "date_dim",
    "household_demographics", "income_band", "inventory", "item", "promotion", "reason", "ship_mode", "store", "store_returns", "store_sales",
    "time_dim", "warehouse", "web_page", "web_returns", "web_sales", "web_site",
]

def statistics(command):
    """What gathers statistics of every table, name -> SQL: the planner of an
    engine over Iceberg knows only the sizes of the files without them."""
    return {table: "%s %s" % (command, table) for table in TABLES}

def load_iceberg(ctx, on, warehouse, host, s3_url, access, scale, step, workers = 16, file_rows = 2000000):
    """The 24 tables as Parquet into the storage, committed to the catalog of
    `warehouse` at `host`. A catalog that asks for a credential has to be at
    127.0.0.1: stroppy sends none over a network without TLS. file_rows: the rows of one file. stroppy's own 65536 make files of a few
    megabytes, and an engine then waits for requests, not for data. stroppy's
    `verify` is skipped: it reads every table back in one thread, an hour at
    100 GB, to see that none is empty, and the statistics gathered next show
    that too. Answers struct(report, values)."""
    rights = ["--catalog-credential", warehouse.credential] if warehouse.credential else []
    if warehouse.scope:
        rights += ["--catalog-scope", warehouse.scope]
    report = stroppy(ctx, on, "tpcds/s3", ["--catalog-uri", address(host, warehouse), "--warehouse", warehouse.location, "--catalog-warehouse", warehouse.name] + rights + [
        "--s3-endpoint", s3_url, "--scale-factor", str(scale), "--load-workers", str(workers), "--file-rows", str(file_rows)], step, skip = ["verify"], env = access.env)
    data = part(report, "tpcds.s3_load")
    return struct(report = report, values = {write_seconds: data["write_seconds"], loaded_bytes: data["total_bytes"]} if data else {})

def _mode(whole, streams):
    return ["--benchmark=true", "--streams", str(streams), "--refresh-set", "1"] if whole else ["--mode", "queries"]

def attach(ctx, on, url, client, scale, whole, steps, step):
    """The first steps of on_loaded(...) alone, for an engine that has to know
    its tables before their statistics are gathered."""
    return stroppy(ctx, on, "tpcds", ["--scale-factor", str(scale)] + _mode(whole, 4), step, client, url, steps = steps, name = "attach")

def on_loaded(ctx, on, url, client, scale, streams, whole, query_timeout, step, skip = [], env = {}):
    """On data that is there: power, throughput, maintenance, throughput,
    maintenance when whole, every query once without it."""
    return stroppy(ctx, on, "tpcds", ["--scale-factor", str(scale)] + _mode(whole, streams) + bounded(query_timeout), step, client, url, skip = skip, env = env)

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

def query_streams(ctx, on, url, client, scale, streams, query_timeout, step):
    """On data that is there, and none of it changed: every query in one
    stream, then in `streams` at once. For a database the whole sequence
    cannot refresh. The answers are checked by the pass that loads."""
    return stroppy(ctx, on, "tpcds", ["--scale-factor", str(scale), "--query-benchmark=true", "--streams", str(streams)] + bounded(query_timeout), step,
                   client, url, streams, skip = ["validate_answers"], name = "streams")

def values(report):
    """What benchmark(...), one_pass(...), on_loaded(...) or
    query_streams(...) yields."""
    read_only = part(report, "tpcds.query_benchmark")
    if read_only != None:
        seconds = {"power": power_seconds, "throughput": throughput_seconds}
        return {seconds[one["name"]]: one["seconds"] for one in read_only["phases"] if one.get("complete") and one["name"] in seconds}
    data = part(report, "tpcds.benchmark")
    if data == None:
        spent = query_seconds(report, "tpcds_query_")
        return {pass_seconds: spent} if spent > 0 else {}
    out = {power_seconds: data["t_pt"] * 3600.0, throughput_seconds: data["t_tt"] * 3600.0, maintenance_seconds: data["t_dm"] * 3600.0}
    if data.get("sequence_valid"):
        out[qphds] = data["qphds_at_sf"]
    return out
