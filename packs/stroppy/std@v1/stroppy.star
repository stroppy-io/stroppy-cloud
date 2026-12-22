# stroppy: runs any of its scripts and reads the report. TPC-C, TPC-DS and
# the rest are layers over it.
load("@source", "metric")
load("@test", "failure", "progress")

IMAGE = "ghcr.io/stroppy-io/stroppy:v6.7.1.79"
_out, _report, _config = "/out", "/report.json", "/stroppy/config.json"
# What the platform must not read whole: the histogram of every stream and
# the rows each query returned. The file a test saves is stroppy's own.
_heavy = ["metrics.*.series", "workload_reports.*.data.runs.*.*.streams.*.queries.*.rows"]

failed = failure("stroppy_failed")
no_report = failure("no_report")
failures = [failed, no_report]

def progress_of(key):
    """How far a step is: step("work", progress = progress_of("work")). By the
    step's own series: an earlier invocation's stays at its end."""
    return progress(ratio = metric('max(stroppy_progress_ratio{stroppy_step="%s"})' % key),
                    activities = metric('stroppy_progress_current{stroppy_step="%s"} and stroppy_progress_activity_active{stroppy_step="%s"} > 0' % (key, key)))

def stroppy(ctx, on, script, args, step, env = {}, name = None):
    """One invocation on the machine `on`. Answers struct(data, path): the
    report, and where the file lies on the machine for ctx.save. Its metrics
    go to the agent of the machine."""
    config = {"version": "1"}
    agent = ctx.collector(on).endpoint
    if agent != "":
        config["global"] = {"exporter": {"name": "otlp", "otlpExport": {"otlpHttpEndpoint": agent.removeprefix("http://"), "otlpEndpointInsecure": True}}}
    result = ctx.container(on, IMAGE, args = ["run", script] + args + ["--log-mode", "production", "--no-save-report", "--report-file", _out + _report, "-f", _config],
                           files = {_config: json.encode(config)}, out = _out, env = env, step = step, name = name)
    read = ctx.file.read(on, result.out + _report, omit = _heavy) if result.out else None
    data = json.decode(read.text, default = None) if read != None and read.ok else None
    if not result.ok:
        ctx.fail(failed, cause = result)
    if type(data) != "dict":
        ctx.fail(no_report)
    return struct(data = data, path = result.out + _report)

# The driver's names for the size of its pool, by the family of the driver.
_pool = {"postgres": ["postgres.maxConns", "postgres.minConns"], "sql": ["sql.maxOpenConns", "sql.maxIdleConns"]}

def target(client, url, connections):
    """The arguments that point stroppy at a database: the product's client,
    its address and how many connections to hold."""
    out = ["-d", client.driver, "-D", "url=" + url]
    for name in _pool.get(client.pool, []):
        out += ["-D", "%s=%d" % (name, connections)]
    for name in sorted(client.options):
        out += ["-D", "%s=%s" % (name, client.options[name])]
    return out

def query_seconds(report, prefix):
    """The time of one pass over a query set: tpch_q, tpcds_query_."""
    total = 0.0
    for name, one in report.data.get("metrics", {}).items():
        if name.startswith(prefix) and name.endswith("_duration") and one.get("count", 0) > 0:
            total += one["average"]
    return total / 1000

def part(report, kind):
    """What one benchmark wrote into the report; None without it."""
    for one in report.data.get("workload_reports", []):
        if one.get("kind") == kind and one.get("status") == "ok":
            return one.get("data")
    return None
