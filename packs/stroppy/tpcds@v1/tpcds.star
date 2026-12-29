# TPC-DS over stroppy: the benchmark sequence, in a database or over the
# tables stroppy/iceberg-load wrote.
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
power_seconds = measure("power_seconds", unit = "s", better = "lower")
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")
maintenance_seconds = measure("maintenance_seconds", unit = "s", better = "lower")

TABLES = [
    "call_center", "catalog_page", "catalog_returns", "catalog_sales", "customer", "customer_address", "customer_demographics", "date_dim",
    "household_demographics", "income_band", "inventory", "item", "promotion", "reason", "ship_mode", "store", "store_returns", "store_sales",
    "time_dim", "warehouse", "web_page", "web_returns", "web_sales", "web_site",
]

_whole = ["--benchmark=true", "--refresh-set", "1"]
_once = ["--mode", "queries"]

def attach(ctx, on, url, client, scale, steps, step):
    """The first steps of on_loaded(...) alone, for an engine that has to know
    its tables before their statistics are gathered."""
    return stroppy(ctx, on, "tpcds", ["--scale-factor", str(scale)] + _once, step, client, url, steps = steps, name = "attach")

def on_loaded(ctx, on, url, client, scale, query_timeout, step, skip = []):
    """On data that is there: every query once."""
    return stroppy(ctx, on, "tpcds", ["--scale-factor", str(scale)] + _once + bounded(query_timeout), step, client, url, skip = skip)

def scored(ctx, on, url, client, scale, streams, query_timeout, step, loaded, env = {}):
    """The whole sequence on Iceberg tables load_iceberg(..., verify = True)
    has just written: stroppy checks that they are that load, counts its time
    into the score and gathers Trino's statistics itself. Impala needs an empty
    database of its own in the url: its updates change copies made there."""
    return stroppy(ctx, on, "tpcds", ["--scale-factor", str(scale), "--streams", str(streams)] + _whole + loaded.proof.args + bounded(query_timeout), step, client, url,
                   env = dict(loaded.proof.env, **env), files = loaded.proof.files)

def benchmark(ctx, on, url, client, scale, streams, query_timeout, step, dialect = None, workers = 16):
    """In a database that keeps its own tables: the load and the sequence, one
    invocation. dialect: the product's DIALECT, when it has one."""
    return stroppy(ctx, on, "tpcds", [
        "--scale-factor", str(scale), "--streams", str(streams), "--load-workers", str(workers)] + _whole + bounded(query_timeout) + (
        ["--sql-dialect", dialect] if dialect else []), step, client, url, streams if streams > workers else workers)

def one_pass(ctx, on, url, client, scale, query_timeout, step, dialect = None, workers = 16):
    """The load and every query once."""
    return stroppy(ctx, on, "tpcds", [
        "--scale-factor", str(scale), "--load-workers", str(workers)] + _once + bounded(query_timeout) + (["--sql-dialect", dialect] if dialect else []), step,
                   client, url, workers)

def values(report):
    """What a run yields: ctx.record(values(report))."""
    data = part(report, "tpcds.benchmark")
    if data == None:
        spent = query_seconds(report, "tpcds_query_")
        return {pass_seconds: spent} if spent > 0 else {}
    # The report's t_pt is not this time: the formula takes it once for every stream.
    out = {}
    for name, count, m in [("power", 1, power_seconds), ("throughput", 2, throughput_seconds), ("maintenance", 2, maintenance_seconds)]:
        spent = [p["seconds"] for p in data.get("phases") or [] if p["name"].startswith(name) and p["status"] == "completed"]
        if len(spent) == count:
            out[m] = spent[0] if count == 1 else spent[0] + spent[1]
    if data.get("sequence_valid"):
        out[qphds] = data["qphds_at_sf"]
    return out
