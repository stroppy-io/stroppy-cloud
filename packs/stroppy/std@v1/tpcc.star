# TPC-C over stroppy: how to load it, how to measure it, what it yields.
# When to do either, and which number is the result, the test says.
load("@source", "metric")
load("@test", "input", "measure", "minutes")
load("stroppy.star", "part", "stroppy")

fields = struct(
    warehouses = input.int("warehouses", min = 1, max = 100000, default = 10, facet = "scale"),
    vus = input.int("vus", min = 1, max = 100000, default = 64, facet = "workload"),
    duration = input.duration("duration", default = minutes(10), facet = "workload"),
)

def gigabytes(warehouses):
    return warehouses * 0.1

# The value is stroppy's report's only; the series is the live rate it stands on.
tpmc = measure("tpmc", unit = "tpmC", better = "higher", series = metric('sum(rate(stroppy_tx_commits_total{tx_name="new_order"}[1m])) * 60'))
errors = measure("errors", unit = "short", better = "lower", series = metric("sum(stroppy_terminal_errors_total)"))

def _target(url, driver, warehouses, connections):
    out = ["-d", driver, "-D", "url=" + url, "--scale-factor", str(warehouses)]
    if driver == "pg":
        out += ["-D", "postgres.maxConns=%d" % connections, "-D", "postgres.minConns=%d" % connections]
    return out

def load_data(ctx, on, url, warehouses, step, driver = "pg", workers = 16):
    """Schema, rows, indexes and the check of what was written."""
    return stroppy(ctx, on, "tpcc/tx", _target(url, driver, warehouses, workers) + ["--no-steps", "workload", "--load-workers", str(workers)], step)

def measure_rate(ctx, on, url, warehouses, vus, duration, step, driver = "pg"):
    """The transactions alone, on data that is there."""
    return stroppy(ctx, on, "tpcc/tx", _target(url, driver, warehouses, vus) + [
        "--steps", "workload", "--executor", "constant-vus", "--vus", str(vus), "--duration", str(duration)], step)

def values(report):
    """What a measured run yields: ctx.record(values(report))."""
    found = report.data.get("errors", {})
    out = {errors: found.get("terminal_errors", 0)}
    compliance = part(report, "tpcc.compliance")
    if compliance != None and compliance.get("tpm_c", 0) > 0:
        out[tpmc] = compliance["tpm_c"]
    return out
