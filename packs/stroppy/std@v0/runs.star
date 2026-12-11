# The runs of a stroppy workload and the client it runs with. A test asks
# for `runs`, a list of stroppy invocations: each one is a run of its own
# (a window named after it), with its scenario, step filters, typed extra
# flags and thresholds. One run is the default; a series (8, 16, 64 VUs)
# is the same list longer. `driver`, `connection` and `machine_baseline` are the
# client: the stroppy driver options, the connection's protocol options,
# and the machine baseline before the runs.
#
# Every knob names the stroppy parameter it maps to; the authority is the
# stroppy release itself (`stroppy run <workload> --help`, `stroppy help
# drivers`, `stroppy help config-file`, `stroppy baseline --help`).
load("@test", "input", "rule", "failure", "file", "minutes", "seconds")

# A stroppy step id; an execution graph's steps carry their path.
_step_pattern = "^[a-z][a-z0-9_-]*(/[a-z][a-z0-9_-]*)*$"
# A typed stroppy flag without its dashes (--load-workers -> load-workers).
_flag_pattern = "^[a-z][a-z0-9-]*$"
_go_duration = "([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+"

# The language's max and min are measure aggregates: numbers use these.
def _max(a, b):
    return a if a >= b else b

def _min(a, b):
    return a if a <= b else b

CONSTANT_VUS = "constant-vus"
SHARED_ITERATIONS = "shared-iterations"

_day = minutes(24 * 60)

# The platform's run budget: a margin for schema and data load over the
# scenario's own bound, the load time per gigabyte, and the ceiling of an
# iteration-bounded run whose wall time stroppy cannot know.
_margin = minutes(30)
_load_per_gb_s = 180
_iterations_ceiling = _day

# A list of steps names no step until one is chosen: a new row of the form
# must not come with the first step already in it.
_step_rules = [rule("this.all(s, s != null)", "step_chosen")]

def _step(steps):
    """A step a run names: one of the script's, when the test knows them."""
    if steps:
        return input.choice("step", steps, optional = True)
    return input.string("step", pattern = _step_pattern, min_len = 1, max_len = 64, optional = True)

def run_fields(vus_default = 8, vus_max = 100000, scheduled = False, steps = None):
    """The fields of one run: the scenario, its filters and its bounds. A
    run of a workload that owns its schedule (a named TPC-H mode, the
    TPC-DS benchmark) has no scenario and no filters: stroppy fixes its
    workers, its iterations and its steps, and refuses a run with its own."""
    name = input.string("name", pattern = "^[a-z][a-z0-9_-]*$", min_len = 1, max_len = 64, default = "main")
    bounds = [
        input.duration("warmup", min = seconds(0), max = minutes(60), default = seconds(0), group = "scenario"),
        input.duration("query_timeout", min = seconds(0), max = _day, default = seconds(0), group = "scenario"),
        input.string("drain_timeout", pattern = "^(none|" + _go_duration + ")$", max_len = 32, optional = True,
                     group = "scenario"),
        input.int("seed", min = 0, optional = True, group = "scenario"),
        input.duration("timeout", gt = seconds(0), max = minutes(7 * 24 * 60), optional = True, group = "scenario"),
        input.choice("log_level", ["debug", "info", "warn", "error"], default = "info", group = "run"),
    ]
    rest = [
        input.map("extra_params", value = input.string("value", max_len = 4096), max_entries = 64, optional = True,
                  group = "run",
                  rules = [rule("this.all(k, k.matches('" + _flag_pattern + "'))", "extra_param_key")]),
        input.object("thresholds", group = "thresholds", fields = [
            input.float("p99_ms", gt = 0, optional = True, unit = "ms"),
            input.float("error_rate", min = 0, max = 1, optional = True),
        ]),
    ]
    if scheduled:
        return [name] + bounds + rest
    return [name] + [
        input.choice("executor", [CONSTANT_VUS, SHARED_ITERATIONS], default = CONSTANT_VUS, group = "scenario"),
        input.int("vus", min = 1, max = vus_max, default = vus_default, group = "scenario"),
        input.duration("duration", gt = seconds(0), max = _day, optional = True, group = "scenario"),
        input.int("iterations", min = 1, optional = True, group = "scenario"),
    ] + bounds + [
        input.list("steps", item = _step(steps), max_items = 32, unique = True, optional = True, group = "steps",
                   rules = _step_rules),
        input.list("no_steps", item = _step(steps), max_items = 32, unique = True, optional = True, group = "steps",
                   rules = _step_rules),
    ] + rest

# A field the launch leaves unset is absent from `this`, as in the v0.7 form.
def _set_in(key):
    return "('%s' in this && this.%s != null)" % (key, key)

def _filled(key):
    return "('%s' in this && this.%s != null && size(this.%s) > 0)" % (key, key, key)

_run_rules = [
    rule("this.executor != 'constant-vus' || " + _set_in("duration"), "constant_vus_needs_duration"),
    rule("this.executor != 'shared-iterations' || " + _set_in("iterations"), "shared_iterations_needs_count"),
    rule("this.executor != 'constant-vus' || !" + _set_in("iterations"), "iterations_executor"),
    rule("this.executor != 'shared-iterations' || !" + _set_in("duration"), "duration_executor"),
    rule("!" + _filled("steps") + " || !" + _filled("no_steps"), "steps_exclusive"),
]

# A row the user has just added to a list has none of its fields yet. A field
# without a default reads as missing there: a rule that walks the list tests
# such a field for presence first. A field with a default reads as its default.
def has(row, key):
    return "(" + row + " != null && '" + key + "' in " + row + ")"

# A rule for a list of rows with a name: two rows never share one. A row that
# names nothing yet takes no part.
def names_unique():
    named = lambda row: has(row, "name") + " && " + row + ".name != null"
    return ("this.filter(r, " + named("r") + ").map(r, r.name)" +
            ".all(n, this.filter(x, " + named("x") + " && x.name == n).size() == 1)")

def runs_input(vus_default = 8, vus_max = 100000, scheduled = False, steps = None):
    """The runs of a test: one run by default, any series by adding items."""
    first = {"name": "main"}
    if not scheduled:
        first.update(vus = vus_default, executor = CONSTANT_VUS, duration = minutes(1))
    return input.list(
        "runs",
        item = input.object("run", fields = run_fields(vus_default, vus_max, scheduled, steps),
                            rules = [] if scheduled else _run_rules),
        min_items = 1, max_items = 64, default = [first], group = "runs",
        rules = [rule(names_unique(), "run_names_unique")],
    )

# -- The driver: stroppy's protocol-neutral options (`stroppy help drivers`). --

def _counts(names):
    return [input.int(n, min = 0, max = 65535, optional = True) for n in names]

def _lifetimes(names):
    return [input.duration(n, min = seconds(0), max = _day, optional = True) for n in names]

_query_exec_modes = ["cache_statement", "cache_describe", "describe_exec", "exec", "simple_protocol"]

def _postgres_fields():
    return (_counts(["max_conns", "min_conns", "min_idle_conns"]) + _lifetimes(["max_conn_lifetime", "max_conn_idle_time"]) +
            _counts(["description_cache_capacity", "statement_cache_capacity"]) + [
        input.choice("trace_log_level", ["trace", "debug", "info", "warn", "error", "none"], optional = True),
        input.choice("default_query_exec_mode", _query_exec_modes, optional = True),
    ])

def _sql_fields():
    return _counts(["max_open_conns", "max_idle_conns"]) + _lifetimes(["conn_max_lifetime", "conn_max_idle_time"])

driver = input.object("driver", group = "driver", fields = [
    input.choice("default_insert_method", ["native", "columnar", "plain_bulk", "plain_query"], optional = True),
    input.int("bulk_size", min = 1, max = 1000000, optional = True, unit = "rows"),
    input.object("pool", fields = _postgres_fields() + _sql_fields()),
    input.object("postgres", fields = _postgres_fields()),
    input.object("sql", fields = _sql_fields()),
    input.object("insert_progress", fields = [
        input.bool("enabled", optional = True),
        input.choice("mode", ["off", "log", "metrics", "both"], optional = True),
        input.duration("interval", gt = seconds(0), max = minutes(60), optional = True),
        input.duration("stall_after", gt = seconds(0), max = _day, optional = True),
    ]),
    input.object("transactions", fields = [
        input.choice("default_isolation", ["db_default", "read_uncommitted", "read_committed", "repeatable_read",
                                           "serializable"], optional = True),
        input.bool("fold_begin", optional = True),
    ]),
])

# -- The connection: the protocol's own options, on the URL or the driver. --

_sslmodes = ["disable", "require", "verify-full"]

def _connection_fields(driver_name):
    if driver_name == "pg":
        return [input.choice("sslmode", _sslmodes, optional = True),
                input.string("application_name", max_len = 64, optional = True),
                input.choice("query_exec_mode", _query_exec_modes, optional = True)]
    if driver_name == "crdb":
        return [input.choice("sslmode", _sslmodes, optional = True),
                input.string("application_name", max_len = 64, optional = True)]
    if driver_name == "mysql":
        return [input.choice("tls", ["false", "preferred", "skip-verify", "true"], optional = True),
                input.string("charset", pattern = "^[a-z0-9_]+$", max_len = 32, optional = True)]
    if driver_name == "ydb":
        return [input.text("ca_cert", optional = True, secret = True),
                input.string("auth_token", max_len = 4096, optional = True, secret = True),
                input.string("auth_user", max_len = 128, optional = True),
                input.string("auth_password", max_len = 256, optional = True, secret = True),
                input.bool("tls_insecure_skip_verify", optional = True)]
    if driver_name == "picodata":
        return [input.choice("query_exec_mode", ["exec", "cache_statement", "cache_describe", "describe_exec"],
                             optional = True)]
    return []

def connection_input(driver_name):
    """The connection options of the engine's protocol; None when it has none."""
    fields = _connection_fields(driver_name)
    return input.object("connection", fields = fields, group = "driver") if fields else None

# -- The machine baseline: `stroppy baseline` on the runner before the runs. --

machine_baseline = input.object("machine_baseline", group = "baseline", fields = [
    input.bool("enabled", default = False),
    input.list("tiers", item = input.choice("tier", ["noop", "wire"]), max_items = 2, unique = True, optional = True),
    input.bool("quick", default = False),
    input.int("vus", min = 1, max = 4096, optional = True),
    input.int("rows", min = 1000, max = 100000000, optional = True),
    input.duration("duration", gt = seconds(0), max = minutes(10), optional = True),
])
baseline_report = file("baseline", kind = "json")
baseline_failed = failure("baseline_failed")
threshold_exceeded = failure("threshold_exceeded", params = ["run", "threshold", "value", "limit"])

def baseline_args(b):
    """`stroppy baseline`: the JSON report on stdout, nothing saved."""
    out = ["baseline", "--json", "--no-save", "--download", "always"]
    if b["quick"]:
        out.append("--quick")
    if b["tiers"]:
        out += ["--tiers", ",".join(b["tiers"])]
    for key in ["vus", "rows"]:
        if b[key] != None:
            out += ["--" + key, str(b[key])]
    if b["duration"] != None:
        out += ["--duration", str(b["duration"])]
    return out

# -- The command line of one run. --

def _camel(key):
    parts = key.split("_")
    return parts[0] + "".join([p[0].upper() + p[1:] for p in parts[1:] if p])

def _set(out, path, value):
    if value != None:
        out.append("-D")
        out.append("%s=%s" % (path, _text(value)))

def _text(value):
    if type(value) == "bool":
        return "true" if value else "false"
    return str(value)

def _block(out, prefix, values):
    for key in sorted(values.keys()):
        _set(out, prefix + _camel(key), values[key])

# The pool families: pgx pools on the postgres wire, database/sql on the rest.
_pool_family = {"pg": "postgres", "crdb": "postgres", "mysql": "sql", "picodata": "sql", "ydb": "sql"}

# connectionsPerCPU: a TPC-C transaction is ~18 statements with a round
# trip each, so a connection idles between them; eight per database vCPU
# keeps the cores busy and still stops 10k virtual users from becoming 10k
# backends (PostgreSQL 17 on 8 vCPU: 1049 tps with 32 connections, 1280
# with 64).
_connections_per_cpu = 8

def pool_size(st, peak):
    """The client's connections: one per virtual user or load worker, up to
    eight per vCPU of the database machines; without them the users decide."""
    db = getattr(st, "db", None)
    cpus = 0
    if db != None:
        for m in db.all():
            cpus += m.hardware.cpu
    return peak if cpus == 0 else _min(peak, _connections_per_cpu * cpus)

def driver_args(i, engine, st, peak, auto):
    """The -D options of the run's driver: the form's, then auto tuning's
    pool and insert method for the keys the form left unset."""
    out = []
    d = i.driver
    _set(out, "defaultInsertMethod", d["default_insert_method"])
    _set(out, "bulkSize", d["bulk_size"])
    for block in ["pool", "postgres", "sql", "insert_progress", "transactions"]:
        _block(out, _camel(block) + ".", d[block])
    connection = getattr(i, "connection", None)
    if connection != None and connection.get("query_exec_mode") != None:
        _set(out, "postgres.defaultQueryExecMode", connection["query_exec_mode"])
    if connection != None and connection.get("tls_insecure_skip_verify") != None:
        _set(out, "tlsInsecureSkipVerify", connection["tls_insecure_skip_verify"])
    if connection != None and connection.get("auth_user") != None:
        _set(out, "authUser", connection["auth_user"])
    # The engine's own client options: a stand-issued CA, say.
    options = getattr(engine, "client_options", None)
    if options != None:
        for key, value in sorted(options(i).items()):
            _set(out, key, value)
    if not auto:
        return out
    family = _pool_family.get(engine.driver)
    if family != None:
        conns = pool_size(st, peak)
        keys = {"postgres": ["maxConns", "minConns"], "sql": ["maxOpenConns", "maxIdleConns"]}[family]
        for key in keys:
            if d["pool"].get(_snake(key)) == None and d[family].get(_snake(key)) == None:
                _set(out, family + "." + key, conns)
    # CockroachDB's native COPY streams a worker's partition in one
    # transaction; under load its commit deadline passes and the load fails
    # with RETRY_COMMIT_DEADLINE_EXCEEDED (stroppy#303). Small plain-bulk
    # INSERTs commit inside it; a workload that names its own method wins.
    if engine.driver == "crdb" and d["default_insert_method"] == None:
        _set(out, "defaultInsertMethod", "plain_bulk")
    return out

def _snake(key):
    out = ""
    for c in key.elems():
        out += "_" + c.lower() if c.isupper() else c
    return out

_url_options = ["sslmode", "application_name", "tls", "charset"]

# The characters a URL option's value keeps; every other byte is written as
# %XX in UTF-8, which the driver reads back.
_url_plain = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~"
_hex = "0123456789ABCDEF"

def _url_value(value):
    out = []
    for byte in bytes(value).elems():
        out.append(chr(byte) if chr(byte) in _url_plain else "%" + _hex[byte >> 4] + _hex[byte & 15])
    return "".join(out)

def url_with(url, connection):
    """The URL with the connection's URL options — sslmode and application
    name on the postgres wire, tls and charset in a MySQL DSN — in place of
    the ones the URL carries: a driver takes the first value of a key. A
    value is percent-encoded, so a name may hold any character."""
    if connection == None:
        return url
    given = [key for key in _url_options if connection.get(key) != None]
    if not given:
        return url
    base, asked, query = url.partition("?")
    kept = []
    if asked:
        for option in query.split("&"):
            if option != "" and option.partition("=")[0] not in given:
                kept.append(option)
    for key in given:
        kept.append("%s=%s" % (key, _url_value(connection[key])))
    return base + ("?" + "&".join(kept) if kept else "")

def otlp_export(endpoint, headers):
    """Stroppy's OTLP exporter for a collector: HTTP behind a URL (plain when
    the URL is), gRPC behind a host:port. The headers are the comma-separated
    key=value list every export carries."""
    if endpoint.startswith("http://"):
        out = {"otlpHttpEndpoint": endpoint[len("http://"):], "otlpEndpointInsecure": True}
    elif endpoint.startswith("https://"):
        out = {"otlpHttpEndpoint": endpoint[len("https://"):]}
    else:
        out = {"otlpGrpcEndpoint": endpoint}
    if headers != "":
        out["otlpHeaders"] = headers
    return out

def config_file(run, connection, exporter = None):
    """The parts of a run only a config file carries: the seed, the
    collector's exporter and the connection's secrets. None when the run
    needs no file."""
    out = {"version": "1"}
    if run["seed"] != None or exporter != None:
        out["global"] = {}
        if run["seed"] != None:
            out["global"]["seed"] = run["seed"]
        if exporter != None:
            out["global"]["exporter"] = {"name": "otlp", "otlpExport": exporter}
    secrets = {}
    if connection != None:
        if connection.get("auth_token") != None:
            secrets["authToken"] = connection["auth_token"]
        if connection.get("auth_password") != None:
            secrets["authPassword"] = connection["auth_password"]
        if connection.get("ca_cert") != None:
            secrets["caCertFile"] = CA_FILE
    if secrets:
        out["drivers"] = {"default": secrets}
    return out if len(out) > 1 else None

CONFIG_FILE = "/stroppy/config.json"
CA_FILE = "/stroppy/ca.pem"

def scenario_args(run, scheduled = False, kept = []):
    """The run's scenario and filters as stroppy flags. A workload that owns
    its schedule takes none of them; `kept` are steps no run may take (a
    brought database's drop_schema)."""
    out = ["--log-level", run["log_level"]]
    if not scheduled:
        out += ["--executor", run["executor"], "--vus", str(run["vus"])]
        if run["iterations"] != None:
            out += ["--iterations", str(run["iterations"])]
        if run["duration"] != None:
            out += ["--duration", str(run["duration"])]
        if run["steps"]:
            out += ["--steps", ",".join([s for s in run["steps"] if s not in kept])]
        else:
            skipped = (run["no_steps"] or []) + [s for s in kept if s not in (run["no_steps"] or [])]
            if skipped:
                out += ["--no-steps", ",".join(skipped)]
    if run["query_timeout"].seconds > 0:
        out += ["--query-timeout", str(run["query_timeout"])]
    if run["drain_timeout"] != None:
        out += ["--drain-timeout", run["drain_timeout"]]
    extra = run["extra_params"] or {}
    for key in sorted(extra.keys()):
        out.append("--%s=%s" % (key, extra[key]))
    return out

def run_bound(run, data_gb):
    """How long a run may take: its own timeout, or its scenario's bound with
    headroom and the load of its data, or a day for iterations."""
    if run["timeout"] != None:
        return run["timeout"]
    # A run whose workload owns its schedule runs for as long as its mode does.
    if "executor" not in run or run["executor"] == SHARED_ITERATIONS:
        return _iterations_ceiling + run["warmup"]
    d = run["duration"]
    loads = (not run["steps"] or "load_data" in run["steps"]) and "load_data" not in (run["no_steps"] or [])
    return d + seconds(d.seconds // 2) + run["warmup"] + _margin + seconds(int(_load_per_gb_s * data_gb) if loads else 0)

def peak_vus(i):
    """The most virtual users one run holds at once."""
    peak = 1
    for run in i.runs:
        peak = _max(peak, run.get("vus", 0))
    return peak

def check_thresholds(ctx, run, p99_ms, iterations, failed):
    """The run's pass/fail bounds over its report: p99 latency and the share
    of failed iterations."""
    limits = run["thresholds"]
    if limits["p99_ms"] != None and p99_ms != None and p99_ms > limits["p99_ms"]:
        ctx.fail(threshold_exceeded, run = run["name"], threshold = "p99_ms", value = str(p99_ms), limit = str(limits["p99_ms"]))
    if limits["error_rate"] != None and iterations > 0:
        rate = failed / iterations
        if rate > limits["error_rate"]:
            ctx.fail(threshold_exceeded, run = run["name"], threshold = "error_rate", value = str(rate),
                     limit = str(limits["error_rate"]))

runs = struct(
    runs_input = runs_input,
    run_fields = run_fields,
    driver = driver,
    connection_input = connection_input,
    machine_baseline = machine_baseline,
    baseline_report = baseline_report,
    baseline_failed = baseline_failed,
    baseline_args = baseline_args,
    threshold_exceeded = threshold_exceeded,
    driver_args = driver_args,
    url_with = url_with,
    otlp_export = otlp_export,
    config_file = config_file,
    scenario_args = scenario_args,
    run_bound = run_bound,
    peak_vus = peak_vus,
    pool_size = pool_size,
    check_thresholds = check_thresholds,
    CONFIG_FILE = CONFIG_FILE,
    CA_FILE = CA_FILE,
    SHARED_ITERATIONS = SHARED_ITERATIONS,
)
