# Shared declaration for a Stroppy invocation on an engine's stand. Dataset
# size and script-specific flags belong to the workload, not the engine.
load("@test", "test", "input", "step", "measure", "file", "failure", "rank", "hw_class", "minutes", "seconds", "at", "rule", "pick", "refusal", "refuse")
load("@stand", "role", "link")
load("@source", "cel", "metric")
load("@ui", "pages", "section", "grid", "stat", "sparkline", "chart", "code", "percentiles")
load("pages.star", "cols")
load("stroppy.star", "stroppy", "OUT", "REPORT")
load("runs.star", "runs", "has")
load("scripts.star", "scripts")

STROPPY = stroppy.release("6.7.1")

load_workers = input.int("load_workers", min = 0, max = 1024, default = 1)
# The windows of a run: its warm-up wait, its load and its measurement;
# each run of `runs` has its own, named after it.
step_warmup = step("warmup")
step_measure = step("measure", progress = STROPPY.progress)
step_load = step("load", progress = STROPPY.progress)
step_baseline = step("baseline")
# A brought database answers its probe query before any run.
step_probe = step("probe")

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
# The report's own counters, each a measure: what errors sums, apart.
failed_iterations = measure("failed_iterations", unit = "short", better = "lower", series = metric("sum(stroppy_failed_iterations_total)"))
failed_queries = measure("failed_queries", unit = "short", better = "lower", series = metric("sum(stroppy_failed_queries_total)"))
retries = measure("retries", unit = "short", better = "lower", series = metric("sum(stroppy_retry_attempts_total)"))
# The latency of every transaction kind, in ms, under quantile and tx; the
# error rate of every transaction kind.
tx_latency = metric(STROPPY.latency_ms)
tx_errors = metric("sum by (tx_name) (rate(stroppy_tx_errors_total[1m]))")

# -- What the Metrics tab of a run opens with --
# The tab is the run's explorer, and these are its picks: the workload's own
# rates and the machines, then what the engine watches (engine.metrics). A
# pick reads a stored name with fn, by and agg, or a whole expression.
def _line(expr, label, value):
    """An expression as one named line: the lines of one panel are told apart by a label each one sets."""
    return 'label_replace(%s, "%s", "%s", "", "")' % (expr, label, value)

def _or(*lines):
    return " or ".join(lines)

_iteration = "sum by (le) (rate(stroppy_iteration_duration_bucket[1m]))"

workload_metrics = [
    pick("tps", name = "stroppy_tps"),
    pick("qps", name = "stroppy_queries_per_second"),
    pick("transactions", name = "stroppy_transactions_total", fn = "rate", by = ["tx_name"]),
    pick("latency", expr = _or(*[_line("histogram_quantile(%s, %s)" % (q, _iteration), "quantile", q) for q in ["0.5", "0.95", "0.99"]])),
    pick("errors", expr = _or(
        _line("sum(rate(stroppy_terminal_errors_total[1m]))", "errors", "terminal"),
        _line("sum(rate(stroppy_failed_queries_total[1m]))", "errors", "failed query"))),
    pick("cpu", name = "docker.container.cpu.percent"),
    pick("memory", name = "docker.container.memory.bytes"),
]
load_duration = measure("load_duration_seconds", unit = "s", better = "lower")

def latency(key, quantile):
    expr = "histogram_quantile(%s, sum by (le) (rate(stroppy_iteration_duration_bucket[1m])))" % quantile
    return measure(key, unit = "ms", better = "lower", series = metric(expr))

latencies = [(latency("latency_p50_ms", 0.5), "p50", 0.5), (latency("latency_p95_ms", 0.95), "p95", 0.95), (latency("latency_p99_ms", 0.99), "p99", 0.99)]
report = file("report", kind = "json", schema = STROPPY.report_schema)
# The deferred deliveries a strict TPC-C run records, one JSON line each.
delivery = file("delivery", kind = "text")
# The engine's tuning as its servers took it (_tuning).
tuning = file("tuning", kind = "json")

# What a configuration file is called: the tuning section shows these.
_CONFIG_SUFFIXES = (".conf", ".cnf", ".cfg", ".ini", ".toml", ".yml", ".yaml", ".properties", ".sql")
runner_failed = failure("stroppy_failed")
# A script stroppy cannot run on an engine yet: the engine names it in
# `broken` with the stroppy issue that tracks it, and a launch is refused
# before the queue instead of failing on its machines.
stroppy_issue = refusal("stroppy_issue", params = ["issue"])
probe_failed = failure("probe_failed")       # cause = the probe's container result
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
    for m, key in [(failed_iterations, "failed_iterations"), (failed_queries, "failed_queries"), (retries, "retry_attempts")]:
        values[m] = e.get(key, 0)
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
    if body.strip() == "":
        return None     # the SQL comes from a file of stroppy's instead
    for line in body.splitlines():
        if line.strip().startswith("--="):
            return body
    return "--= inline\n" + body

def _score(data, kind, key):
    for payload in data.get("workload_reports", []):
        if payload["kind"] == kind and payload["schema"] == 1 and payload["status"] == "ok":
            return payload["data"].get(key, 0)
    return 0

def _dialect(i, engine, script, params):
    # An engine whose server needs a dialect of a script carries the rule:
    # `dialects` is a dict script -> dialect, or a function of the inputs that
    # returns one. A dialect the workload names itself wins.
    dialects = getattr(engine, "dialects", {})
    if not hasattr(dialects, "keys"):
        dialects = dialects(i)
    if script in dialects and "sql-dialect" not in params and "sql-file" not in params:
        params["sql-dialect"] = dialects[script]

def _baseline(ctx, i, st):
    """`stroppy baseline` on the runner: the stroppy ceiling a database run
    can never exceed; its JSON report is a file of the run."""
    result = ctx.container(st.runner.first(), STROPPY.image, args = runs.baseline_args(i.machine_baseline), step = step_baseline)
    data = json.decode(result.stdout, default = None) if result.ok else None
    if type(data) != "dict":
        ctx.fail(runs.baseline_failed, cause = result)
    ctx.save(runs.baseline_report, data)

def _tuning(ctx, i, st, engine):
    """Saves the configuration files of the stand's services and jobs as the
    first machine of each got them — postgresql.conf, my.cnf, patroni.yml,
    haproxy.cfg, settings.sql… — each under `# name: path`, a file the same
    text on two of them once, an empty one not at all; then what the engine adds that lives in no
    file (`engine.tuning(i, st)`: name -> text, its server's flags). A
    metrics exporter's files are no tuning."""
    blocks, seen = [], {}
    for key in dir(st):
        svc = getattr(st, key)
        if type(svc) not in ("service", "job") or svc.count == 0 or svc.files == None or "exporter" in svc.image:
            continue
        files = svc.files(svc.first().machine) if type(svc.files) == "function" else svc.files
        for path in sorted(files.keys()):
            text = files[path]
            if type(text) != "string" or not text.strip() or not path.endswith(_CONFIG_SUFFIXES) or seen.get(path + "\n" + text):
                continue
            seen[path + "\n" + text] = True
            blocks.append("# %s: %s\n%s" % (key, path, text.rstrip("\n")))
    own = getattr(engine, "tuning", None)
    if own != None:
        extra = own(i, st)
        for name in sorted(extra.keys()):
            blocks.append("# %s\n%s" % (name, extra[name].rstrip("\n")))
    ctx.save(tuning, {"text": "\n\n".join(blocks)})

def _run(ctx, i, st, engine, script, parameters, score, scheduled, options):
    _tuning(ctx, i, st, engine)
    if i.machine_baseline["enabled"]:
        _baseline(ctx, i, st)
    params = dict(parameters(i))
    params.update(options.fields.params(i))
    _dialect(i, engine, script, params)
    # A strict TPC-C run writes its deferred deliveries to a file of the
    # output directory: stroppy gets the container's path, the run reads the
    # machine's.
    delivery_name = params.get("delivery-results")
    if delivery_name != None:
        params["delivery-results"] = OUT + "/" + delivery_name
    connection = getattr(i, "connection", None)
    url = runs.url_with(engine.url(st, i), connection)
    runner = st.runner.first()
    # An engine bound to a managed YDB database names its resource; stroppy
    # then runs with the provider's IAM credentials for it.
    managed = getattr(engine, "managed_ydb", None)
    run_args = {"managed_ydb": managed} if managed != None else {}
    # An engine whose clients authenticate with a certificate of the run's
    # TLS group names the client's membership.
    client_tls = getattr(engine, "client_tls", None)
    if client_tls != None and client_tls(i) != None:
        run_args["tls"] = client_tls(i)
    peak = max_number(options.concurrent(i), i.load_workers if hasattr(i, "load_workers") else 0)
    driver = runs.driver_args(i, engine, st, peak, getattr(i, "tuning", "stock") == "auto")
    # The steps an engine keeps from every run, of those the script has.
    kept = [s for s in getattr(engine, "kept_steps", lambda i: [])(i) if s in scripts.steps(script)]
    probe = getattr(engine, "probe_sql", None)
    if probe != None:
        _probe(ctx, i, runner, engine, url, driver, probe(i), run_args)
    # Stroppy reads its exporter from a config file: the collector of the
    # machine it runs on, so the progress and the latencies reach the
    # platform's store.
    endpoint = ctx.collector(runner).endpoint
    exporter = runs.otlp_export(endpoint) if endpoint != "" else None
    for run in i.runs:
        if run["warmup"].seconds > 0:
            ctx.sleep(run["warmup"], step = step_warmup, name = run["name"])
        args = STROPPY.args(script, engine.driver, url, params) + driver + runs.scenario_args(run, scheduled, kept)
        files = {}
        config = runs.config_file(run, connection, exporter)
        if config != None:
            args += ["-f", runs.CONFIG_FILE]
            files[runs.CONFIG_FILE] = json.encode(config)
        if connection != None and connection.get("ca_cert") != None:
            files[runs.CA_FILE] = connection["ca_cert"]
        planned = run.get("duration")
        if options.measure_from != None:
            # One invocation loads and measures: the measure window opens when
            # stroppy announces its workload step.
            windows = [step_load, at(STROPPY.step_started(options.measure_from), step_measure, expected = planned)]
            planned = None
        else:
            windows = step_measure
        result = ctx.container(runner, STROPPY.image, args = args, out = OUT, files = files, step = windows,
                               name = run["name"], expected = planned, **run_args)
        _collect(ctx, result, runner, script, score, options, run)
        if delivery_name != None and result.out:
            deliveries = ctx.file.read(runner, result.out + "/" + delivery_name)
            if deliveries.ok:
                ctx.save(delivery, deliveries.text)

def _probe(ctx, i, runner, engine, url, driver, sql, run_args):
    """One execution of the probe query through the engine's driver."""
    args = STROPPY.args("execute_sql", engine.driver, url, {"sql-body": sql_sections(sql)}) + driver + [
        "--executor", runs.SHARED_ITERATIONS, "--vus", "1", "--iterations", "1"]
    result = ctx.container(runner, STROPPY.image, args = args, out = OUT, step = step_probe, **run_args)
    # stroppy exits 0 on a failed query; its report tells: completed, or
    # completed_with_errors.
    read = ctx.file.read(runner, result.out + REPORT) if result.ok and result.out else None
    data = json.decode(read.text, default = None) if read != None and read.ok else None
    if type(data) != "dict" or data.get("status") != "completed":
        ctx.fail(probe_failed, cause = result)

# What a run leaves out of the report it reads: the histogram of every
# stream and the rows every query returned. A full benchmark's report is
# larger than an activity may answer (the TPC-H full one is 24 MB, 71 KB
# without them), and no measure needs either. The file the run saves is
# stroppy's own, whole: it leaves the machine as it is.
_REPORT_OMIT = [
    "metrics.*.series",
    "workload_reports.*.data.runs.*.*.streams.*.queries.*.rows",
]

def _collect(ctx, result, runner, script, score, options, run):
    read = ctx.file.read(runner, result.out + REPORT, omit = _REPORT_OMIT) if result.out else None
    if read == None or not read.ok:
        if not result.ok:
            ctx.fail(runner_failed, cause = result)
        ctx.fail(report_missing, error = read.error if read != None else "no output directory")
    data = json.decode(read.text, default = None)
    if type(data) != "dict" or data.get("schema") != 4 or data.get("kind") != "run" or data.get("workload") != script or "metrics" not in data or "errors" not in data:
        ctx.fail(report_invalid)
    ctx.save(report, m = runner, path = result.out + REPORT)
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
    # stroppy writes a report for a failed or canceled run too, and exits
    # nonzero; the report's status says it when the exit does not.
    if not result.ok or data.get("status") not in ["completed", "completed_with_errors"]:
        ctx.fail(runner_failed, cause = result)
    if options.after_run != None:
        options.after_run(ctx, data)
    runs.check_thresholds(ctx, run, values.get(latencies[2][0]), data)

# benchmark is a test of stroppy runs of one script on an engine's stand:
# the runs of `runs`, one after another, each a window named after it.
#   headline: the measure the row and the rank lead with (the score's, else qps).
#   query_set: the run times a query set per statement; a complete single-stream
#     pass is recorded as query_geomean_ms and query_total_seconds.
#   measure_from: the stroppy step the measurement starts at; the load before
#     it is a step of its own.
#   extra: struct(measures, values(data)) — measures read from the report's
#     workload reports.
#   can_start(st, i): the package's own refusal before anything is bound;
#     refusals names what it may refuse with.
#   vus_default, vus_max: the virtual users of a run, when the shared
#     default and bound do not fit the engine.
#   scheduled: the workload's mode owns its schedule (a named TPC-H mode,
#     the TPC-DS benchmark): its runs take no executor, VUs, iterations,
#     duration or step filters, and stroppy's own stand.
#   load_cell: the run table's load cell of this script (a widget); by
#     default the script's name.
#   more_measures, alerts, more_failures: the test's own beyond the shared.
#   page: pages(...) arguments over the shared row and results.
#   after_run(ctx, data): the test's own checks of a run's report.
#   mode: the script's named mode the test runs, which fixes the script
#     fields it takes (scripts.star).
# The inputs that name the engine's stand: those its `subject` reads
# (version, topology). Runs compete only with runs of the same stand.
def stand_inputs(engine):
    subject = getattr(engine, "subject", "")
    names = {}
    rest = subject
    for _ in range(len(subject)):
        at = rest.find("inputs.")
        if at < 0:
            break
        rest = rest[at + len("inputs."):]
        name = ""
        for ch in rest.elems():
            if not (ch.isalnum() or ch == "_"):
                break
            name += ch
        names[name] = True
    return [x for x in engine.inputs if x.key in names]

def benchmark(key, engine, script, inputs, data, parameters, scale = None,
              analytics = False, scheduled = False, score = None, workers = None, rules = [],
              headline = None, query_set = False, measure_from = None, extra = None,
              can_start = None, refusals = None, vus_default = 8, vus_max = 100000, load_cell = None,
              more_measures = [], alerts = [], more_failures = [], page = None,
              after_run = None, mode = None):
    if script not in engine.scripts:
        fail("engine does not support " + script)
    client_inputs = [runs.runs_input(vus_default, vus_max, scheduled, scripts.steps(script, mode)),
                     runs.driver, runs.machine_baseline]
    if getattr(engine, "managed_ydb", None) != None:
        # The platform hands stroppy the managed database's own config file
        # with the provider's credentials: no seed file beside it, no
        # connection options of its own.
        rules = rules + [rule("(!('runs' in root) || root.runs.all(r, !" + has("r", "seed") + " || r.seed == null))", "managed_ydb_seed")]
    else:
        connection = runs.connection_input(engine.driver)
        if connection != None:
            client_inputs.append(connection)
    # The script's own fields the test leaves to the shared declaration.
    # An engine on the gp dialect is of the Greenplum family: no TPC-H
    # refresh functions, no unlogged tables.
    dialects = getattr(engine, "dialects", None)
    mpp = type(dialects) == "dict" and dialects.get("tpch/tx") == "gp"
    fields = scripts.fields(script, engine.driver, mode, taken = [x.key for x in engine.inputs + inputs], mpp = mpp)
    inputs = inputs + fields.inputs
    rules = rules + fields.rules + getattr(engine, "rules", [])
    # The sessions the stand and the client's pool are sized for: the
    # workload's own number, else the most virtual users one run holds.
    options = struct(query_set = query_set, extra = extra, measure_from = measure_from, data = data,
                     scheduled = scheduled, after_run = after_run, fields = fields,
                     concurrent = lambda i: workers(i) if workers != None else runs.peak_vus(i))

    # What an engine is told of the workload: its script, the data it loads
    # and the sessions it holds. The engine's refusal check and its stand
    # read the same facts.
    def facts(i):
        return {"script": script, "raw_data_gb": data(i), "vus": options.concurrent(i)}

    def stand(i, env):
        runner = role("runner", generator = True)
        raw = data(i)
        disk = -int(-(raw * 3 + 2) // 1) if raw > 0 else 1
        concurrent = options.concurrent(i)
        items = engine.stand(i, env, struct(
            data_gb = disk,
            load_workers = i.load_workers if hasattr(i, "load_workers") and i.load_workers > 0 else concurrent,
            analytics = analytics,
            runner = runner,
            **facts(i),
        ))
        client = engine.client(items, i)
        return items + [runner] + ([link(runner, client)] if client != None else [])

    def run(ctx, i, st):
        _run(ctx, i, st, engine, script, parameters, score, scheduled, options)

    lead = headline if headline != None else (score.measure if score != None else qps)
    measures = [qps, tps, errors, failed_iterations, failed_queries, retries, load_duration] + [m for m, _, _ in latencies]
    if score != None:
        measures.append(score.measure)
    if query_set:
        measures += [query_geomean, query_total]
    if extra != None:
        measures += extra.measures
    measures += more_measures
    probed = hasattr(engine, "probe_sql")
    # Steps in the order the run takes them: the run list draws them as its stages.
    steps = ([step_baseline] + ([step_probe] if probed else []) + [step_warmup] +
             ([step_load] if measure_from != None else []) + [step_measure])
    own = {}
    # An engine may refuse a launch on the bound stand; it gets the
    # workload's facts beside it, and its refusals travel with every test of it.
    engine_can_start = getattr(engine, "can_start", None)
    issue = getattr(engine, "broken", {}).get(script)

    def start_or_refuse(i, st):
        if issue != None:
            refuse(stroppy_issue, issue = issue)
        if can_start != None:
            can_start(i, st)
        if engine_can_start != None:
            engine_can_start(i, st, struct(**facts(i)))

    own["can_start"] = start_or_refuse
    refusals = (refusals or []) + getattr(engine, "refusals", []) + ([stroppy_issue] if issue != None else [])
    if refusals:
        own["refusals"] = refusals
    # The row of the run table: the stand the engine names — `subject` is a
    # CEL expression over the run's inputs —, then the load and the result.
    row = {}
    if hasattr(engine, "subject"):
        row[cols.subject] = fmt("stand", **{"subject": cel(engine.subject)})
    row[cols.workload] = load_cell if load_cell != None else fmt("workload", workload = script)
    row[cols.result] = grid(stat(lead.value()), sparkline(qps.series()))
    row[cols.p99] = stat(latencies[2][0].value())
    row[cols.errors] = stat(errors.value())
    shown = {
        "row": row,
        "results": section("results",
            grid(stat(lead.value()), stat(errors.value()), stat(load_duration.value())),
            chart(qps.series()),
            percentiles(tx_latency),
            grid(stat(failed_iterations.value()), stat(failed_queries.value()), stat(retries.value())),
            chart(tx_errors)),
    }
    # The overview shows the engine's tuning under the package's own block.
    tuned = section("tuning", code(tuning.at("$.text")))
    if page != None:
        shown.update(page)
    shown["overview"] = grid(shown["overview"], tuned, cols = 1) if "overview" in shown else tuned
    return test(key,
        inputs = engine.inputs + inputs + client_inputs,
        stand = stand, run = run, rules = rules,
        steps = steps,
        measures = measures, files = [report, runs.baseline_report, tuning] + ([delivery] if script.startswith("tpcc/") else []),
        failures = [runner_failed, report_missing, report_invalid, runs.baseline_failed, runs.threshold_exceeded] + more_failures +
                   ([probe_failed] if probed else []),
        alerts = alerts,
        metrics = workload_metrics + list(getattr(engine, "metrics", [])),
        pages = pages(**shown),
        score = lead,
        system = getattr(engine, "system", None),
        ranks = [rank("best", lead, aggregate = "best", compare_by = stand_inputs(engine) + ([scale] if scale != None else []),
                      partition = [hw_class()])],
        **own,
    )
