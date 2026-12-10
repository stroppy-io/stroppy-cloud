# The parameters of stroppy's built-in scripts on the launch form. The
# authority is the stroppy release itself: stroppy_params.star is generated
# from its `probe -o json` and carries every workload parameter with its
# type, default and limits. This file only decides where a parameter
# applies — which driver reads it, which named mode allows it — and adds
# the rules stroppy states in prose. A field keeps stroppy's default and
# passes a flag only when the launch changes it. The fields hold for every
# run of a test; a run changes one with its extra_params.
load("@test", "input", "rule")
load("stroppy_params.star", "WORKLOADS")

# The test's own scale under the package's names: what stroppy calls the
# scale factor of TPC-C is its warehouses, of TPC-B its branches.
_scale_keys = {"tpcc/tx": "warehouses", "tpcc/procs": "warehouses", "tpcb/tx": "branches", "tpcb/procs": "branches"}

# Parameters a test fixes itself or that belong to another product (the S3
# datasets): never a field.
_fixed = ["mode", "benchmark", "dataset-id", "s3-metrics-url"]

# Drivers that generate TPC-H and TPC-DS query streams.
_stream_drivers = ["pg", "mysql", "crdb", "noop"]

# The parameters only one driver reads.
_driver_only = {"pg-unlogged": ["pg", "noop"], "ydb-store-mode": ["ydb", "noop"],
                "pico-motion-row-max": ["picodata", "noop"], "pico-vdbe-opcode-max": ["picodata", "noop"]}

# The groups of the form.
_groups = {
    "scale-factor": "data", "warehouse-start": "data", "rows": "data", "accounts": "data",
    "load-items": "load", "load-workers": "load", "pg-unlogged": "load", "ydb-store-mode": "load",
    "sql-dialect": "sql", "sql-file": "sql", "schema-file": "sql", "sql-body": "sql",
    "pico-motion-row-max": "picodata", "pico-vdbe-opcode-max": "picodata",
    "inject-point": "faults", "inject-action": "faults", "inject-every": "faults", "inject-occurrence": "faults",
}

# Values stroppy checks in prose only: the isolation names of its drivers
# and the fault injector's points and actions.
_choices = {
    "tx-isolation": ["read_uncommitted", "read_committed", "repeatable_read", "serializable", "db_default", "conn", "none"],
    "inject-point": ["before_commit", "before_abort", "executor_start", "executor_end"],
    "inject-action": ["error", "crash"],
}

_go_duration = "^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
_file_pattern = "^[A-Za-z0-9._/-]+$"
_text_params = ["sql-body"]

def _group(name):
    if name in _groups:
        return _groups[name]
    if name.startswith("query-") or name in ["streams", "refresh-functions", "refresh-set", "validate-force", "cache-state"]:
        return "queries"
    return "transactions"

def _applies(script, driver, mode, name, mpp = False):
    if name in _fixed:
        return False
    # The Greenplum family has no refresh functions (stroppy#301) and no
    # unlogged tables.
    if mpp and name in ["refresh-functions", "refresh-set", "pg-unlogged"]:
        return False
    if name in _driver_only and driver not in _driver_only[name]:
        return False
    streams = driver in _stream_drivers
    if name in ["streams", "query-stream", "query-seed", "refresh-functions", "query-benchmark", "query-repetitions", "query-warmup"] and not streams:
        return False
    # The strict terminal model needs a transactional isolation, which
    # Picodata lacks.
    if name in ["terminal-model", "delivery-results"] and driver == "picodata":
        return False
    if script == "tpch/tx" and mode != None:
        # A named mode owns its schedule: no query stream or refresh
        # functions; a refreshing mode loads logged; full takes no seed.
        if name in ["query-stream", "refresh-functions"]:
            return False
        if name == "pg-unlogged" and mode in ["power", "throughput", "full"]:
            return False
        if name == "query-seed" and mode == "full":
            return False
    if script == "tpch/tx" and mode == None and name == "refresh-set" and not streams:
        return False
    if script == "tpcds":
        if mode == "benchmark" and name in ["query-stream", "pg-unlogged", "schema-file", "sql-file", "query-benchmark", "query-repetitions", "query-warmup"]:
            return False
        if mode != "benchmark" and name == "refresh-set":
            return False
        # YDB runs the baked query set only.
        if driver == "ydb" and name in ["streams", "query-stream", "query-seed"]:
            return False
    return True

def _input(script, param):
    name, kind, default = param["name"], param["type"], param["default"]
    key = _scale_keys.get(script, "scale_factor") if name == "scale-factor" else name.replace("-", "_")
    group = _group(name)
    if kind == "bool":
        return input.bool(key, default = default, optional = default == None, group = group)
    if kind in ["int", "int64", "uint64"]:
        low = param.get("min", 0 if kind == "uint64" else None)
        return input.int(key, min = low, max = param.get("max"), default = default, group = group)
    if kind == "float64":
        return input.float(key, min = param.get("min", 0.001), max = param.get("max"), default = float(default), group = group)
    if kind == "duration":
        return input.string(key, pattern = _go_duration, max_len = 32, default = default, group = group)
    choices = [c for c in param.get("choices", _choices.get(name, [])) if c != ""]
    if choices:
        if default == "":
            return input.choice(key, choices, optional = True, group = group)
        return input.choice(key, choices, default = default, group = group)
    if name in _text_params:
        return input.text(key, default = default, group = group)
    if name == "delivery-results":
        return input.string(key, pattern = "^[A-Za-z0-9][A-Za-z0-9._-]*\\.jsonl$", max_len = 128, default = default, group = group)
    if name.endswith("-file"):
        return input.string(key, pattern = _file_pattern, max_len = 256, optional = True, group = group)
    return input.string(key, max_len = 1024, default = default, group = group)

def _unset(key):
    return "(!('" + key + "' in root) || root." + key + " == null)"

def _rules(script, keys):
    out = []
    if "sql_dialect" in keys and "sql_file" in keys:
        out.append(rule(_unset("sql_dialect") + " || " + _unset("sql_file"), "sql_source_exclusive"))
    if script == "tpch/tx" and "refresh_set" in keys and "refresh_functions" in keys:
        out.append(rule("root.refresh_set == 1 || root.refresh_functions == true", "refresh_set_needs_functions"))
    if "terminal_model" in keys:
        out.append(rule(
            "root.terminal_model != 'strict' || (" +
            "root.runs.all(r, r.executor == 'constant-vus') && " +
            "(" + _unset("tx_isolation") + " || (root.tx_isolation != 'none' && root.tx_isolation != 'conn')) && " +
            "root.spread_warehouses != true)",
            "tpcc_strict_shape"))
    if script == "execute_sql" and "sql_file" in keys:
        out.append(rule("(root.sql_body != '') != !" + _unset("sql_file"), "execute_sql_source"))
    return out

def fields(script, driver, mode = None, taken = [], mpp = False):
    """The script's own fields the test does not declare itself: inputs,
    rules and params(i), the stroppy flags of the fields the launch sets
    away from stroppy's defaults."""
    declared = [(p, _input(script, p)) for p in WORKLOADS[script]["params"] if _applies(script, driver, mode, p["name"], mpp)]
    own = [(p, f) for p, f in declared if f.key not in taken]
    keys = [f.key for _, f in declared]

    def params(i):
        out = {}
        for p, f in own:
            value = getattr(i, f.key, None)
            if p["name"] == "delivery-results":
                # Written only by the strict model, and then always named:
                # the run keeps the file from its output directory.
                if getattr(i, "terminal_model", "stress") == "strict":
                    out[p["name"]] = value
                continue
            if value == None or value == p["default"] or (p["type"] == "float64" and value == float(p["default"])):
                continue
            out[p["name"]] = ("true" if value else "false") if type(value) == "bool" else value
        return out

    return struct(inputs = [f for _, f in own], rules = _rules(script, keys), params = params)

def steps(script, mode = None):
    """The steps a run of the script may name: of its mode, else the default graph's."""
    w = WORKLOADS[script]
    return w["modes"].get(mode, w["steps"]) if mode != None else w["steps"]

scripts = struct(fields = fields, steps = steps)
