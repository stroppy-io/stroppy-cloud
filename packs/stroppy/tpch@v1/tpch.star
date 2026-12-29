# TPC-H over stroppy: the load and the benchmark in one of its modes, or the
# queries alone over the tables stroppy/iceberg-load wrote.
load("@test", "input", "measure", "rule")
load("stroppy/stroppy@v1", "bounded", "part", "query_seconds", "stroppy")

fields = struct(
    scale_factor = input.float("scale_factor", min = 0.001, max = 30000, default = 1, facet = "scale"),
    # full: power and throughput twice, the only mode that yields QphH@SF.
    # power: the queries one after another. throughput: in several streams.
    # pass: the queries once and nothing else, what every database can do.
    mode = input.choice("mode", ["full", "power", "throughput", "power-query-only", "throughput-query-only", "pass"], default = "full", facet = "workload"),
)
# For test(rules = ...): stroppy refuses a full run at any other scale.
rules = [rule("root.mode != 'full' || root.scale_factor in [1.0, 10.0, 30.0, 100.0, 300.0, 1000.0, 3000.0, 10000.0, 30000.0]", "tpch_full_scale")]
# The value is stroppy's report's only; the series is the live rate it stands on.
qphh = measure("qphh", unit = "QphH", better = "higher")
power_seconds = measure("power_seconds", unit = "s", better = "lower")
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")
pass_seconds = measure("pass_seconds", unit = "s", better = "lower")

TABLES = ["customer", "lineitem", "nation", "orders", "part", "partsupp", "region", "supplier"]
# Queries alone have no load to take their seed from; one for every stand, so
# that all of them are asked the same.
_seed = "19620718"
_once = ["--executor", "shared-iterations", "--vus", "1", "--iterations", "1"]

def streams(scale_factor):
    """The streams TPC-H 5.3.4 asks for at a standard scale factor."""
    for size, least in [(1, 2), (10, 3), (30, 4), (100, 5), (300, 6), (1000, 7), (3000, 8), (10000, 9), (30000, 10)]:
        if scale_factor <= size:
            return least
    return 10

def at_once(scale, mode):
    """How many queries run side by side: what a database is tuned for."""
    return streams(scale) if mode == "full" or mode.startswith("throughput") else 1

def tpch(ctx, on, url, client, scale, mode, query_timeout, step, dialect = None, workers = 16):
    """Schema, rows, indexes and the benchmark: one invocation, its report.
    dialect: the product's DIALECT, when it has one."""
    if mode == "pass":
        return stroppy(ctx, on, "tpch/tx", [
            "--scale-factor", str(scale), "--load-workers", str(workers)] + _once + bounded(query_timeout) + (
            ["--sql-dialect", dialect] if dialect else []), step, client, url, workers)
    many = streams(scale)
    running = at_once(scale, mode)
    pool = running + 1 if running > 1 else 1
    return stroppy(ctx, on, "tpch/tx", [
        "--scale-factor", str(scale), "--mode", mode, "--streams", str(many), "--load-workers", str(workers)] + bounded(query_timeout) + (["--sql-dialect", dialect] if dialect else []), step,
                   client, url, pool if pool > workers else workers)

def attach(ctx, on, url, client, scale, steps, step):
    """The first steps of on_loaded(...) alone, for an engine that has to know
    its tables before their statistics are gathered."""
    return stroppy(ctx, on, "tpch/tx", ["--scale-factor", str(scale)] + _once, step, client, url, steps = steps, name = "attach")

def refreshes(mode):
    """Whether the mode changes the tables: only such one yields a score."""
    return mode in ["full", "power", "throughput"]

def on_loaded(ctx, on, url, client, scale, mode, query_timeout, step, loaded, skip = [], env = {}):
    """On the Iceberg tables load_iceberg(...) has just written. A mode with
    updates takes them by the report of the load: stroppy compares the tables
    with it but not their rows, which one thread would read for hours. On
    Impala it works on copies of its own."""
    args = ["--scale-factor", str(scale)] + bounded(query_timeout)
    if mode == "pass":
        return stroppy(ctx, on, "tpch/tx", args + _once, step, client, url, skip = skip)
    args += ["--mode", mode, "--streams", str(streams(scale))]
    if not refreshes(mode):
        return stroppy(ctx, on, "tpch/tx", args + ["--query-seed", _seed], step, client, url, at_once(scale, mode), skip = skip)
    return stroppy(ctx, on, "tpch/tx", args + loaded.proof.args + ["--skip-load-verification=true"], step, client, url, at_once(scale, mode) + 1,
                   env = dict(loaded.proof.env, **env), files = loaded.proof.files)

def values(report):
    """What a run yields: ctx.record(values(report))."""
    data, out = part(report, "tpch.benchmark"), {}
    if data == None:
        spent = query_seconds(report, "tpch_q")
        return {pass_seconds: spent} if spent > 0 else out
    if data.get("qphh_at_size", 0):
        out[qphh] = data["qphh_at_size"]
    for run in data.get("runs") or []:
        if data.get("selected_run") in [None, run.get("number")]:
            for name, m in [("power", power_seconds), ("throughput", throughput_seconds)]:
                phase = run.get(name) or {}
                if phase.get("complete") and phase.get("measurement_seconds") != None:
                    out[m] = phase["measurement_seconds"]
    return out
