# TPC-H over stroppy: the load and the benchmark in one of its modes.
load("@source", "metric")
load("@test", "input", "measure")
load("stroppy.star", "part", "stroppy", "target")

fields = struct(
    scale_factor = input.float("scale_factor", min = 0.001, max = 10000, default = 1, facet = "scale"),
    # full: power and throughput twice, the only mode that yields QphH@SF.
    # power: the queries one after another. throughput: in several streams.
    mode = input.choice("mode", ["full", "power", "throughput", "power-query-only", "throughput-query-only"], default = "full", facet = "workload"),
)
# The value is stroppy's report's only; the series is the live rate it stands on.
qphh = measure("qphh", unit = "QphH", better = "higher", series = metric("sum(stroppy_queries_per_second{}) * 3600"))
power_seconds = measure("power_seconds", unit = "s", better = "lower")
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")

def streams(scale_factor):
    """The streams TPC-H 5.3.4 asks for at a standard scale factor."""
    for size, least in [(1, 2), (10, 3), (30, 4), (100, 5), (300, 6), (1000, 7), (3000, 8), (10000, 9)]:
        if scale_factor <= size:
            return least
    return 9

def tpch(ctx, on, url, client, scale, mode, step, dialect = None, workers = 16):
    """Schema, rows, indexes and the benchmark: one invocation, its report.
    dialect: the product's DIALECT, when it has one."""
    many = streams(scale)
    pool = many + 1 if mode == "full" or mode.startswith("throughput") else 1
    return stroppy(ctx, on, "tpch/tx", target(client, url, pool if pool > workers else workers) + [
        "--scale-factor", str(scale), "--mode", mode, "--streams", str(many), "--load-workers", str(workers)] + (["--sql-dialect", dialect] if dialect else []), step)

def values(report):
    """What a run yields: ctx.record(values(report))."""
    data, out = part(report, "tpch.benchmark"), {}
    if data == None:
        return out
    if data.get("qphh_at_size", 0):
        out[qphh] = data["qphh_at_size"]
    for run in data.get("runs", []):
        if data.get("selected_run") in [None, run.get("number")]:
            for name, m in [("power", power_seconds), ("throughput", throughput_seconds)]:
                phase = run.get(name) or {}
                if phase.get("complete") and phase.get("measurement_seconds") != None:
                    out[m] = phase["measurement_seconds"]
    return out
