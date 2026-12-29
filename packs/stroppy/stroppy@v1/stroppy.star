# stroppy: runs any of its scripts and reads the report. TPC-C, TPC-DS and
# the rest are packages over it.
load("@source", "metric")
load("@test", "failure", "input", "measure", "minutes", "pick", "progress")

IMAGE = "ghcr.io/stroppy-io/stroppy:v6.9.0.81"
# Where a script leaves its files.
OUT = "/out"
_report, _config = "/report.json", "/stroppy/config.json"
# What the platform must not read whole: the histogram of every stream, the
# rows each query returned and the rate of every warehouse. The file a test
# saves is stroppy's own.
_heavy = ["metrics.*.series", "workload_reports.*.data.runs.*.*.streams.*.queries.*.rows", "workload_reports.*.data.pacing.warehouse_rates"]

failed = failure("stroppy_failed")
no_report = failure("no_report")
failures = [failed, no_report]

# -- What its loads share --
fields = struct(
    vus = input.int("vus", min = 1, max = 100000, default = 64, facet = "workload"),
    duration = input.duration("duration", default = minutes(10), facet = "workload"),
    query_timeout = input.duration("query_timeout", default = minutes(60), facet = "workload"),
)
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(stroppy_tps)"))
qps = measure("qps", unit = "reqps", better = "higher", series = metric("sum(stroppy_queries_per_second)"))
errors = measure("errors", unit = "short", better = "lower", series = metric("sum(stroppy_terminal_errors_total)"))
# The tail of one iteration, which is one transaction.
latency = measure("latency_p99_ms", unit = "ms", better = "lower", series = metric("histogram_quantile(0.99, sum by (le) (rate(stroppy_iteration_duration_bucket[1m])))"))
# How fast an analytic benchmark goes while it runs; its score comes from the
# report alone.
queries_per_hour = measure("queries_per_hour", unit = "short", better = "higher", series = metric("sum(stroppy_queries_per_second) * 3600"))

# -- What the Metrics tab of a run opens with. A test adds its database's own. --
def _line(expr, label, value):
    """An expression as one named line of a panel."""
    return 'label_replace(%s, "%s", "%s", "", "")' % (expr, label, value)

_iteration = "sum by (le) (rate(stroppy_iteration_duration_bucket[1m]))"
# The library's docker.container.cpu.percent is an average since the start of
# the container, and it misses the workload's job: the machine itself is read.
_machines = [pick("cpu", expr = '100 * (1 - avg by ("graphene.agent") (rate(node_cpu_seconds_total{mode="idle"}[1m])))'), pick("memory", name = "docker.container.memory.bytes")]
_errors = pick("errors", expr = " or ".join([
    _line("sum(rate(stroppy_terminal_errors_total[1m]))", "errors", "terminal"),
    _line("sum(rate(stroppy_failed_queries_total[1m]))", "errors", "failed query"),
]))
_qps = pick("qps", name = "stroppy_queries_per_second")

def transaction_metrics_of(buckets):
    """The same lines with the latency of another histogram: a load whose
    iteration is not one transaction gives its own."""
    return [
        pick("tps", name = "stroppy_tps"), _qps, pick("transactions", name = "stroppy_transactions_total", fn = "rate", by = ["tx_name"]),
        pick("latency", expr = " or ".join([_line("histogram_quantile(%s, %s)" % (q, buckets), "quantile", q) for q in ["0.5", "0.95", "0.99"]])),
        _errors,
    ] + _machines

transaction_metrics = transaction_metrics_of(_iteration)
query_metrics = [_qps, _errors] + _machines

def progress_of(key):
    """How far a step is: step("work", progress = progress_of("work")). By the
    step's own series: an earlier invocation's stays at its end."""
    return progress(ratio = metric('max(stroppy_progress_ratio{stroppy_step="%s"})' % key),
                    activities = metric('stroppy_progress_current{stroppy_step="%s"} and stroppy_progress_activity_active{stroppy_step="%s"} > 0' % (key, key)))

# The driver's names for the size of its pool, by the family of the driver.
_pool = {"postgres": ["postgres.maxConns", "postgres.minConns"], "sql": ["sql.maxOpenConns", "sql.maxIdleConns"]}

def stroppy(ctx, on, script, args, step, client = None, url = "", connections = 0, steps = [], skip = [], env = {}, files = {}, name = None):
    """One invocation on the machine `on`. Answers struct(data, path): the
    report, and where the file lies on the machine for ctx.save. Its metrics
    go to the agent of the machine.

    client, url: the database's own, as its package gives them; connections:
    how many to hold, the driver's default without it. steps: the script's
    only steps. skip: those it leaves out, with the ones the client keeps
    from every load (keeps = [...]). files: what the script reads, path ->
    content."""
    how = []
    if client != None:
        how = ["-d", client.driver, "-D", "url=" + url]
        for option in _pool.get(client.pool, []) if connections else []:
            how += ["-D", "%s=%d" % (option, connections)]
        for option in sorted(client.options):
            how += ["-D", "%s=%s" % (option, client.options[option])]
    skipped = list(skip) + list(getattr(client, "keeps", []))
    if steps:
        how += ["--steps", ",".join([one for one in steps if one not in skipped])]
    elif skipped:
        how += ["--no-steps", ",".join(skipped)]

    # A database of the cloud: the platform writes the file, with its token
    # and the agent, and takes no other.
    managed = getattr(client, "managed", None)
    config = {"version": "1"}
    agent = ctx.collector(on).endpoint
    if agent != "":
        config["global"] = {"exporter": {"name": "otlp", "otlpExport": {"otlpHttpEndpoint": agent.removeprefix("http://"), "otlpEndpointInsecure": True}}}
    result = ctx.container(on, IMAGE, args = ["run", script] + how + args + ["--log-mode", "production", "--no-save-report", "--report-file", OUT + _report] + ([] if managed else ["-f", _config]),
                           files = files if managed else dict(files, **{_config: json.encode(config)}), managed_ydb = managed, out = OUT, env = env, step = step, name = name)
    read = ctx.file.read(on, result.out + _report, omit = _heavy) if result.out else None
    data = json.decode(read.text, default = None) if read != None and read.ok else None
    if not result.ok:
        ctx.fail(failed, cause = result)
    if type(data) != "dict":
        ctx.fail(no_report)
    return struct(data = data, path = result.out + _report)

def bounded(query_timeout):
    """No statement of the invocation runs longer: a query cut short is a failed one."""
    return ["--query-timeout", str(query_timeout)]

def query_seconds(report, prefix):
    """The time of one pass over a query set: tpch_q, tpcds_query_. 0 when a
    query failed: without it the pass is no pass."""
    total = 0.0
    for name, one in report.data.get("metrics", {}).items():
        if name.startswith(prefix) and name.endswith("_errors") and one.get("total", 0) > 0:
            return 0
        if name.startswith(prefix) and name.endswith("_duration") and one.get("count", 0) > 0:
            total += one["average"]
    return total / 1000

def part(report, kind):
    """What one benchmark wrote into the report; None without it."""
    for one in report.data.get("workload_reports") or []:
        if one.get("kind") == kind and one.get("status") == "ok":
            return one.get("data")
    return None

def at_rate(ctx, on, script, args, url, client, vus, duration, step):
    """A load that fills its tables and works at once: `vus` users for
    `duration`."""
    return stroppy(ctx, on, script, args + ["--executor", "constant-vus", "--vus", str(vus), "--duration", str(duration)], step, client, url, vus)

def p99_of(report, metric):
    """Within the bucket the 99th percentile falls into, as
    histogram_quantile reads it; None without samples."""
    found = report.data.get("metrics", {}).get(metric, {})
    edges, counts = found.get("bounds") or [], found.get("bucket_counts") or []
    total = 0
    for count in counts:
        total += count
    if not edges or len(counts) != len(edges) + 1 or total == 0:
        return found.get("percentiles", {}).get("p99")
    rank, seen = 0.99 * total, 0
    for i, count in enumerate(counts[:-1]):
        if count and seen + count >= rank:
            lower = edges[i - 1] if i > 0 else 0
            return lower + (edges[i] - lower) * (rank - seen) / count
        seen += count
    return edges[-1]

def values(report):
    """What a load of transactions yields: ctx.record(values(report))."""
    out = {errors: report.data.get("errors", {}).get("terminal_errors", 0)}
    for name, m in [("tps", tps), ("queries_per_second", qps)]:
        found = report.data.get("metrics", {}).get(name)
        if found != None:
            out[m] = found["total"]
    p99 = p99_of(report, "iteration_duration")
    if p99:
        out[latency] = p99
    return out
