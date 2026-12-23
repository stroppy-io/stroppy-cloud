# TPC-C over stroppy: how to load it, how to measure it, what it yields.
# When to do either, and which number is the result, the test says.
load("@source", "metric")
load("@test", "input", "measure")
load("stroppy/stroppy@v1", "part", "stroppy", load_values = "values")

fields = struct(
    warehouses = input.int("warehouses", min = 1, max = 100000, default = 10, facet = "scale"),
    # For a database that has them: load_data and measure_rate take the answer.
    procedures = input.bool("procedures", default = False, facet = "option"),
)

def gigabytes(warehouses):
    return warehouses * 0.1

# The value is stroppy's report's only; the series is the live rate it stands on.
tpmc = measure("tpmc", unit = "tpmC", better = "higher", series = metric('sum(rate(stroppy_tx_commits_total{tx_name="new_order"}[1m])) * 60'))

def load_data(ctx, on, url, client, warehouses, step, workers = 16, procedures = False):
    """Schema, rows, indexes and the check of what was written. client: how
    stroppy speaks to the database, the product's `client`. procedures: the
    transactions live in the database."""
    return stroppy(ctx, on, "tpcc/procs" if procedures else "tpcc/tx", ["--scale-factor", str(warehouses), "--load-workers", str(workers)], step,
                   client, url, workers, skip = ["workload"])

def measure_rate(ctx, on, url, client, warehouses, vus, duration, step, procedures = False):
    """The transactions alone, on data that is there."""
    return stroppy(ctx, on, "tpcc/procs" if procedures else "tpcc/tx", [
        "--scale-factor", str(warehouses), "--executor", "constant-vus", "--vus", str(vus), "--duration", str(duration)], step, client, url, vus, steps = ["workload"])

def values(report):
    """What a measured run yields: ctx.record(values(report))."""
    out = load_values(report)
    compliance = part(report, "tpcc.compliance")
    if compliance != None and compliance.get("tpm_c", 0) > 0:
        out[tpmc] = compliance["tpm_c"]
    return out
