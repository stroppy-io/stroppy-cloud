# Shared declaration for a Stroppy invocation on an engine's stand. Dataset
# size and script-specific flags belong to the workload, not the engine.
load("@test", "test", "input", "step", "measure", "file", "failure", "rank", "hw_class", "minutes", "seconds")
load("@stand", "role", "link")
load("@source", "cel", "metric")
load("@ui", "pages", "section", "grid", "stat", "sparkline", "chart")
load("pages.star", "cols")
load("stroppy.star", "stroppy", "OUT", "REPORT")

STROPPY = stroppy.release("6.6.0")

runner_size = input.size("runner_size", default = "m")
warmup = input.duration("warmup", min = seconds(0), default = seconds(0))
duration = input.duration("duration", min = seconds(1), default = minutes(1))
vus = input.int("vus", min = 1, max = 4096, default = 8)
load_workers = input.int("load_workers", min = 0, max = 1024, default = 1)
step_warmup = step("warmup", expected = lambda i: i.warmup)
step_measure = step("measure", expected = lambda i: i.duration, progress = STROPPY.progress)
step_schedule = step("measure", progress = STROPPY.progress)
step_load = step("load", progress = STROPPY.progress)

# banking/inject: a Macavity fault armed inside the transfers. The server
# needs the Macavity extension; a workload names the fault with these inputs.
inject_point = input.choice("inject_point", ["before_commit", "before_abort", "executor_start", "executor_end"], default = "before_commit")
inject_action = input.choice("inject_action", ["error", "crash"], default = "error")
inject_every = input.int("inject_every", min = 0, default = 25)              # 0: no injection
inject_occurrence = input.int("inject_occurrence", min = 1, default = 1)
inject_inputs = [inject_point, inject_action, inject_every, inject_occurrence]

def inject_parameters(i):
    """The fault flags of banking/inject: merged into the script's own parameters."""
    return {"inject-point": i.inject_point, "inject-action": i.inject_action,
            "inject-every": i.inject_every, "inject-occurrence": i.inject_occurrence}

# The query time of a complete single-stream pass of a query set: a geometric
# mean over the set's statements (none shorter than 0.1 s) and their sum.
query_geomean = measure("query_geomean_ms", unit = "ms", better = "lower")
query_total = measure("query_total_seconds", unit = "s", better = "lower")

# Query sets Stroppy times per query: the prefix of their duration histograms
# and the statement count of a complete pass.
_query_sets = [("tpch_q", 22), ("tpcds_query_", 103)]
_query_floor_ms = 100
_LN2 = 0.6931471805599453

# _ln is the natural logarithm of a positive number: the power of two taken
# out, then the atanh series on the rest (Starlark has no math module).
def _ln(x):
    k = 0
    while x >= 2:
        x = x / 2
        k += 1
    while x < 1:
        x = x * 2
        k -= 1
    y = (x - 1) / (x + 1)
    y2 = y * y
    term = y
    total = y
    n = 1
    while True:
        term = term * y2
        n += 2
        add = term / n
        total += add
        if add < 1e-17:
            break
    return 2 * total + k * _LN2

# _exp is e raised to a power: reduced by powers of two, then the series.
def _exp(x):
    k = int(x / _LN2)
    r = x - k * _LN2
    term = 1.0
    total = 1.0
    n = 1
    while True:
        term = term * r / n
        total += term
        if term < 1e-17:
            break
        n += 1
    while k > 0:
        total = total * 2
        k -= 1
    while k < 0:
        total = total / 2
        k += 1
    return total

qps = measure("qps", unit = "reqps", better = "higher", series = metric("sum(stroppy_queries_per_second{})"))
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(stroppy_tps)"))
errors = measure("errors", unit = "short", better = "lower", series = metric("sum(stroppy_terminal_errors_total)"))
load_duration = measure("load_duration_seconds", unit = "s", better = "lower")

def latency(key, quantile):
    expr = "histogram_quantile(%s, sum by (le) (rate(stroppy_iteration_duration_bucket[1m]) or rate(stroppy_iteration_duration_milliseconds_bucket[1m])))" % quantile
    return measure(key, unit = "ms", better = "lower", series = metric(expr))

latencies = [(latency("latency_p50_ms", 0.5), "p50", 0.5), (latency("latency_p95_ms", 0.95), "p95", 0.95), (latency("latency_p99_ms", 0.99), "p99", 0.99)]
report = file("report", kind = "json", schema = STROPPY.report_schema)
runner_failed = failure("stroppy_failed")
report_missing = failure("report_missing", params = ["error"])
report_invalid = failure("report_invalid")

_load_steps = ["create_schema", "create_schema_column", "set_unlogged", "load_data", "create_indexes",
               "create_foreign_keys", "create_procedures", "create_terminal_procedures", "set_logged", "analyze"]

def _sum(values):
    total = 0
    for value in values:
        total += value
    return total

def _percentile(hist, key, q):
    # Stroppy reports each percentile at the bucket's upper edge. The old
    # result interpolates inside that bucket, like histogram_quantile.
    edges = hist.get("bounds", [])
    counts = hist.get("bucket_counts", [])
    total = _sum(counts)
    if not edges or len(counts) != len(edges) + 1 or total == 0:
        return hist.get("percentiles", {}).get(key)
    rank = q * total
    seen = 0
    for i, count in enumerate(counts):
        if count and seen + count >= rank:
            if i == len(edges):
                return edges[-1]
            lower = edges[i - 1] if i > 0 else 0
            return lower + (edges[i] - lower) * (rank - seen) / count
        seen += count
    return edges[-1]

def report_totals(data):
    values = {}
    metrics = data["metrics"]
    rate = metrics.get("queries_per_second", {}).get("total")
    if rate != None:
        values[qps] = rate
    e = data["errors"]
    values[errors] = max_number(e.get("failed_iterations", 0) + e.get("failed_queries", 0),
                                metrics.get("terminal_errors_total", {}).get("total", 0))
    if metrics.get("iterations_total", {}).get("total", 0) > 0:
        value = metrics.get("tps", {}).get("total", 0)
        if value > 0:
            values[tps] = value
        hist = metrics.get("iteration_duration", {})
        for m, key, q in latencies:
            value = _percentile(hist, key, q)
            if value != None and value > 0:
                values[m] = value
    durations = [s["duration_seconds"] for s in data.get("steps", []) if s["status"] == "completed" and s["name"] in _load_steps]
    if durations:
        values[load_duration] = _sum(durations)
    return values

# query_pass is the query time of a complete, clean single-worker pass: every
# statement of one query set timed, nothing failed, one worker throughout. As
# the old result derived it (headline_derived.go singleStream); None otherwise.
def query_pass(data):
    e = data.get("errors", {})
    if data.get("status") != "completed" or e.get("failed_iterations", 0) + e.get("failed_queries", 0) + e.get("terminal_errors", 0) > 0:
        return None
    workers = 0
    for execution in data.get("executions", {}).values():
        workers = max_number(workers, execution.get("workers", 0))
    if workers != 1:
        return None
    metrics = data["metrics"]
    for prefix, count in _query_sets:
        found = []
        for name, hist in metrics.items():
            if name.startswith(prefix) and name.endswith("_duration") and hist.get("count", 0) > 0 and hist.get("average") != None:
                found.append(hist["average"])
        if not found:
            continue
        if len(found) != count:
            return None
        log_sum = 0.0
        total = 0.0
        for ms in found:
            # The floor counts for the mean, the raw time for the sum, as the
            # old result did.
            log_sum += _ln(max_number(ms, _query_floor_ms))
            total += ms
        return struct(geomean = _exp(log_sum / count), total = total / 1000)
    return None

def query_values(data):
    passed = query_pass(data)
    if passed == None:
        return {}
    return {query_geomean: passed.geomean, query_total: passed.total}

def max_number(a, b):
    return a if a >= b else b

# validation_steps: the steps that read back what the load wrote, which the
# noop and pg-noop drivers cannot answer (workload/steps.go noopValidations);
# a workload on such a driver skips them, as the old compiler did.
_validation_steps = {
    "tpcc/tx": "validate_population", "tpcc/procs": "validate_population",
    "tpch/tx": "validate_answers", "tpcds": "validate_answers", "banking": "verify", "banking/inject": "verify",
}

def validation_steps(script):
    if script in _validation_steps:
        return {"no-steps": _validation_steps[script]}
    return {}

# sql_sections: stroppy reads SQL by its `--= section` markers; a body
# without one runs as a single inline section, as the old config writer did.
def sql_sections(body):
    for line in body.splitlines():
        if line.strip().startswith("--="):
            return body
    return "--= inline\n" + body

def _score(data, kind, key):
    for payload in data.get("workload_reports", []):
        if payload["kind"] == kind and payload["schema"] == 1 and payload["status"] == "ok":
            return payload["data"].get(key, 0)
    return 0

def _run(ctx, i, st, engine, script, parameters, score, scheduled, options):
    if i.warmup.seconds > 0:
        ctx.step(step_warmup)
        ctx.sleep(i.warmup)
    params = dict(parameters(i))
    # An engine whose server needs a dialect of a script carries the rule:
    # `dialects` is a dict script -> dialect, or a function of the inputs that
    # returns one. A dialect the workload names itself wins.
    dialects = getattr(engine, "dialects", {})
    if not hasattr(dialects, "keys"):
        dialects = dialects(i)
    if script in dialects and "sql-dialect" not in params:
        params["sql-dialect"] = dialects[script]
    args = STROPPY.args(script, engine.driver, engine.url(st, i), params,
                        duration = None if scheduled else i.duration, vus = None if scheduled else i.vus)
    runner = st.runner.first()
    # An engine bound to a managed YDB database names its resource; stroppy
    # then runs with the provider's IAM credentials for it.
    managed = getattr(engine, "managed_ydb", None)
    run_args = {"managed_ydb": managed} if managed != None else {}
    if options.measure_from != None:
        # One invocation loads and measures; the measure step opens when the
        # workload step starts. The bound is twice the old planning rate of
        # three minutes per gigabyte, over half an hour.
        ctx.step(step_load)
        job = ctx.start(runner, STROPPY.image, args = args, out = OUT, **run_args)
        ctx.wait.until(condition = STROPPY.step_started(options.measure_from),
                        timeout = minutes(30) + seconds(int(options.data(i) * 360)))
        ctx.step(step_measure)
        result = ctx.wait.done(job)
    else:
        ctx.step(step_schedule if scheduled else step_measure)
        result = ctx.container(runner, STROPPY.image, args = args, out = OUT, **run_args)
    read = ctx.file.read(runner, result.out + REPORT) if result.out else None
    if read == None or not read.ok:
        if not result.ok:
            ctx.fail(runner_failed, cause = result)
        ctx.fail(report_missing, error = read.error if read != None else "no output directory")
    data = json.decode(read.text, default = None)
    if type(data) != "dict" or data.get("schema") != 4 or data.get("kind") != "run" or data.get("workload") != script or "metrics" not in data or "errors" not in data:
        ctx.fail(report_invalid)
    ctx.save(report, data)
    values = report_totals(data)
    if score != None:
        value = _score(data, score.kind, score.field)
        if value > 0:
            values[score.measure] = value
    if options.query_set:
        values.update(query_values(data))
    if options.extra != None:
        values.update(options.extra.values(data))
    ctx.record(values)
    if not result.ok:
        ctx.fail(runner_failed, cause = result)

# benchmark is a test of one Stroppy invocation on an engine's stand.
#   headline: the measure the row and the rank lead with (the score's, else qps).
#   query_set: the run times a query set per statement; a complete single-stream
#     pass is recorded as query_geomean_ms and query_total_seconds.
#   measure_from: the stroppy step the measurement starts at; the load before
#     it is a step of its own.
#   extra: struct(measures, values(data)) — measures read from the report's
#     workload reports.
#   can_start(st, i): the package's own refusal before anything is bound;
#     refusals names what it may refuse with.
#   vus_input: the engine's own count of virtual users, when the shared
#     default does not fit it.
#   load_cell: the run table's load cell of this script (a widget); by
#     default the script's name.
def benchmark(key, engine, script, inputs, data, parameters, scale = None,
              analytics = False, scheduled = False, score = None, workers = None, rules = [],
              headline = None, query_set = False, measure_from = None, extra = None,
              can_start = None, refusals = None, vus_input = None, load_cell = None):
    if script not in engine.scripts:
        fail("engine does not support " + script)
    if not scheduled:
        inputs = inputs + [duration]
    if not scheduled or workers == None:
        inputs = inputs + [vus if vus_input == None else vus_input]
    options = struct(query_set = query_set, extra = extra, measure_from = measure_from, data = data)

    def stand(i, env):
        runner = role("runner", size = i.runner_size, mem = "highcpu", generator = True)
        raw = data(i)
        disk = -int(-(raw * 3 + 2) // 1) if raw > 0 else 1
        concurrent = workers(i) if workers != None else i.vus
        items = engine.stand(i, env, struct(
            script = script,
            data_gb = disk,
            raw_data_gb = raw,
            vus = concurrent,
            load_workers = i.load_workers if hasattr(i, "load_workers") and i.load_workers > 0 else concurrent,
            analytics = analytics,
            longest_step_s = 0 if scheduled else int(i.duration.seconds),
            segment_bound_s = 86400 if scheduled else int(1800 + i.warmup.seconds + 1.5 * i.duration.seconds + 180 * raw),
            runner = runner,
        ))
        client = engine.client(items, i)
        return items + [runner] + ([link(runner, client)] if client != None else [])

    def run(ctx, i, st):
        _run(ctx, i, st, engine, script, parameters, score, scheduled, options)

    lead = headline if headline != None else (score.measure if score != None else qps)
    measures = [qps, tps, errors, load_duration] + [m for m, _, _ in latencies]
    if score != None:
        measures.append(score.measure)
    if query_set:
        measures += [query_geomean, query_total]
    if extra != None:
        measures += extra.measures
    if measure_from != None:
        steps = [step_load, step_measure]
    else:
        steps = [step_warmup, step_schedule if scheduled else step_measure]
    own = {}
    if can_start != None:
        own["can_start"] = can_start
    if refusals != None:
        own["refusals"] = refusals
    # The row of the run table: the stand the engine names — `subject` is a
    # CEL expression over the run's inputs —, then the load and the result.
    row = {}
    if hasattr(engine, "subject"):
        row[cols.subject] = fmt("stand", **{"subject": cel(engine.subject)})
    row[cols.workload] = load_cell if load_cell != None else fmt("workload", workload = script)
    row[cols.result] = grid(stat(lead.value()), sparkline(qps.series()))
    return test(key,
        inputs = engine.inputs + [runner_size, warmup] + inputs,
        stand = stand, run = run, rules = rules,
        steps = steps,
        measures = measures, files = [report], failures = [runner_failed, report_missing, report_invalid],
        pages = pages(
            row = row,
            results = section("results", grid(stat(lead.value()), stat(errors.value()), stat(load_duration.value())), chart(qps.series())),
        ),
        ranks = [rank("best", lead, aggregate = "best", compare_by = [scale] if scale != None else [], partition = [hw_class()])],
        **own,
    )
