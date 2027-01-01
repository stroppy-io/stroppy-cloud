# TPC-C over stroppy: how to load it, how to measure it, what it yields.
# When to do either, and which number is the result, the test says.
load("@source", "metric")
load("@test", "input", "measure", "minutes")
load("stroppy/stroppy@v1", "OUT", "part", "stroppy", "transaction_metrics_of", iteration_latency = "latency", load_values = "values")

# How the terminals of a warehouse work. stress: `vus` users without pauses.
# strict: ten terminals a warehouse with the pauses of the standard; `vus` is
# how many transactions run at once. paced: the same pauses and the same
# `vus`, a user of stroppy for every terminal; for Picodata, which strict refuses.
STRESS, STRICT, PACED = "stress", "strict", "paced"
_strict_steps = ["initialize_terminals", "workload", "delivery_results"]
_terminals_per_warehouse = 10

fields = struct(
    warehouses = input.int("warehouses", min = 1, max = 100000, default = 10, facet = "scale"),
    # For a database that has them: load_data and measure_rate take the answer.
    procedures = input.bool("procedures", default = False, facet = "option"),
    terminals = input.choice("terminals", [STRESS, STRICT], default = STRESS, facet = "option"),
    # In place of `terminals`, for Picodata.
    paced_terminals = input.choice("terminals", [STRESS, PACED], default = STRESS, facet = "option"),
    # Work before the measurement, left out of the result.
    warmup = input.duration("warmup", default = minutes(0), min = minutes(0), facet = "workload"),
)

def gigabytes(warehouses):
    return warehouses * 0.1

# The value is stroppy's report's only; the series is the live rate it stands on.
tpmc = measure("tpmc", unit = "tpmC", better = "higher", series = metric('sum(rate(stroppy_tx_commits_total{tx_name="new_order"}[1m])) * 60'))
# How much of what the pauses of the standard allow; without them there is no such limit.
ceiling = measure("ceiling_percent", unit = "percent", better = "higher")

# A worker of the strict terminals is one endless iteration, a paced user
# waits inside its own: the response time is the transactions'.
_responses = "sum by (le) (%s)" % " or ".join(['label_replace(sum by (le) (rate(%s[1m])), "tx", "%s", "", "")' % (buckets, tx) for tx, buckets in [
    ("new_order", "stroppy_tpcc_new_order_duration_bucket"), ("payment", "stroppy_tpcc_payment_duration_bucket"),
    ("order_status", "stroppy_tpcc_order_status_duration_bucket"), ("delivery", "stroppy_tpcc_delivery_duration_bucket"),
    ("stock_level", "stroppy_tpcc_stock_level_duration_bucket"),
]])
latency = measure("latency_p99_ms", unit = "ms", better = "lower", series = metric("histogram_quantile(0.99, %s)" % _responses))
# What the standard limits: nine New-Orders of ten in five seconds.
response = measure("response_p90_ms", unit = "ms", better = "lower")
transaction_metrics = transaction_metrics_of(_responses)

def _script(procedures):
    return "tpcc/procs" if procedures else "tpcc/tx"

def load_data(ctx, on, url, client, warehouses, step, workers = 16, procedures = False, terminals = STRESS):
    """Schema, rows, indexes and the check of what was written. client: how
    stroppy speaks to the database, the product's `client`. procedures: the
    transactions live in the database; strict terminals need one more."""
    strict = terminals == STRICT
    return stroppy(ctx, on, _script(procedures), ["--scale-factor", str(warehouses), "--load-workers", str(workers)] +
                   (["--terminal-model", STRICT, "--executor", "constant-vus"] if strict else []), step,
                   client, url, workers, skip = _strict_steps if strict else ["workload"])

def measure_rate(ctx, on, url, client, warehouses, vus, duration, step, procedures = False, terminals = STRESS, warmup = minutes(0)):
    """The transactions alone, on data that is there."""
    users = warehouses * _terminals_per_warehouse if terminals == PACED else vus
    args = ["--scale-factor", str(warehouses), "--executor", "constant-vus", "--vus", str(users), "--duration", str(duration)]
    warm = warmup > minutes(0)
    if warm:
        args += ["--warmup", str(warmup)]
    if terminals == STRICT:
        args += ["--terminal-model", STRICT, "--drain-timeout", "90s", "--delivery-results", OUT + "/delivery.jsonl"]
    elif terminals == PACED:
        args += ["--pacing=true"]
    return stroppy(ctx, on, _script(procedures), args, step, client, url, vus,
                   steps = _strict_steps if terminals == STRICT else (["warmup"] if warm else []) + ["workload"])

def values(report):
    """What a measured run yields: ctx.record(values(report))."""
    out = load_values(report)
    iteration = out.pop(iteration_latency, None)
    if iteration:
        out[latency] = iteration
    compliance = part(report, "tpcc.compliance")
    if compliance == None:
        return out
    pacing = compliance.get("pacing") or {}
    # Strict terminals leave the first at zero and answer in `pacing`.
    rate = compliance.get("tpm_c") or pacing.get("measured_tpmc")
    if rate:
        out[tpmc] = rate
    listed = [one for one in compliance.get("transactions") or [] if one["name"] == "new_order"]
    if listed and listed[0].get("p90_ms"):
        out[response] = listed[0]["p90_ms"]
    if compliance.get("paced"):
        # An iteration holds the pauses: New-Order's own answer. Strict
        # terminals give its 90th percentile alone; their histogram holds the
        # warm-up too, a cold cache among the answers.
        out.pop(latency, None)
        if listed and listed[0].get("p99_ms"):
            out[latency] = listed[0]["p99_ms"]
        observed = ((compliance.get("terminal_model") or {}).get("statistics") or {}).get("transactions") or []
        for one, seen in zip(pacing.get("transactions") or [], observed):
            if one["name"] == "new_order" and seen.get("p90_seconds"):
                out[response] = seen["p90_seconds"] * 1000
        share = pacing.get("ceiling_fraction")
        if share:
            out[ceiling] = share * 100
    return out
