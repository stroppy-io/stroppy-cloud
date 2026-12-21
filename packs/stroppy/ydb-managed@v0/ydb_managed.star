load("@provider/yandex", "ydb_dedicated", "ydb_serverless")
load("@test", "input", "measure")
load("@source", "metric")
load("stroppy/std@v0/workload.star", "benchmark", "qps", "tps", "query_geomean")

location_id = input.string("location_id", min_len = 1, max_len = 64, pattern = "^[a-z]{2}-[a-z0-9-]+$", default = "ru-central1")
placement = input.choice("placement", ["two-zones", "three-zones"], default = "two-zones", facet = "system")
resource_preset_id = input.string("resource_preset_id", min_len = 1, max_len = 64, pattern = "^[a-z0-9][a-z0-9-]*$", default = "medium", facet = "system")
node_count = input.int("node_count", default = 3, min = 1, max = 64, facet = "system")
storage_groups = input.int("storage_groups", default = 2, min = 1, max = 1024)
storage_type = input.string("storage_type", min_len = 1, max_len = 32, pattern = "^[a-z][a-z0-9-]*$", default = "ssd")
assign_public_ips = input.bool("assign_public_ips", default = False)
throttling_rcu_limit = input.int("throttling_rcu_limit", default = 0, min = 0, max = 1000000)
provisioned_rcu_limit = input.int("provisioned_rcu_limit", default = 0, min = 0, max = 1000000)
storage_size_limit_gb = input.int("storage_size_limit_gb", default = 50, min = 1, max = 10000)

# -- Inputs of the scripts, the old form's names --
warehouses = input.int("warehouses", min = 1, max = 100000, default = 1, facet = "scale")    # TPC-C
branches = input.int("branches", default = 1, min = 1, max = 100000, facet = "scale")        # TPC-B
scale_factor = input.float("scale_factor", min = 0.001, max = 10000, default = 1.0, facet = "scale")   # TPC-H, TPC-DS
rows = input.int("rows", min = 1, default = 250000, facet = "scale")                          # baseline
load_workers = input.int("load_workers", min = 1, max = 1024, default = 20) # baseline
sql_body = input.text("sql_body", default = "--= probe\nSELECT 1;")
accounts = input.int("accounts", min = 2, max = 100000000, default = 100, facet = "scale")   # banking

# -- Measures beyond the run's own --
# TPC-C: the value is stroppy's compliance report's only; the series is the live New-Order rate per minute.
tpmc = measure("tpmc", unit = "tpmC", better = "higher", series = metric('sum(rate(stroppy_tx_commits_total{tx_name="new_order"}[1m])) * 60'))

_key = "database"

def _dedicated(i, env, workload):
    return [ydb_dedicated(_key, location_id = i.location_id, zones = 2 if i.placement == "two-zones" else 3,
                          resource_preset_id = i.resource_preset_id, node_count = i.node_count, storage_groups = i.storage_groups,
                          storage_type = i.storage_type, assign_public_ips = i.assign_public_ips)]

def _serverless(i, env, workload):
    return [ydb_serverless(_key, location_id = i.location_id, throttling_rcu_limit = i.throttling_rcu_limit,
                           provisioned_rcu_limit = i.provisioned_rcu_limit, storage_size_limit_gb = i.storage_size_limit_gb)]

def _engine(inputs, stand, scripts, subject):
    return struct(inputs = inputs, stand = stand, scripts = scripts, driver = "ydb", managed_ydb = _key,
                  url = lambda st, i: getattr(st, _key).endpoint, client = lambda items, i: None, subject = subject)

# The scripts the old catalog gave each web service: serverless YDB has no
# column store, so the analytic scripts stay with the dedicated one.
dedicated = _engine([location_id, placement, resource_preset_id, node_count, storage_groups, storage_type, assign_public_ips],
                    _dedicated, ["tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
                    # The run table's name of the database: a CEL expression over the run's inputs.
                    "'YDB dedicated · ' + inputs.resource_preset_id + ' ×' + string(inputs.node_count)")
serverless = _engine([location_id, throttling_rcu_limit, provisioned_rcu_limit, storage_size_limit_gb],
                     _serverless, ["tpcb/tx", "execute_sql", "baseline", "banking"], "'YDB serverless'")

# -- One test per script and web service --
def _tpcc(key, engine):
    """TPC-C: tpmC is recorded only from stroppy's compliance report."""
    return benchmark(key, engine, "tpcc/tx", [warehouses], lambda i: i.warehouses * 0.1,
                     lambda i: {"scale-factor": i.warehouses}, scale = warehouses, headline = tpmc,
                     score = struct(kind = "tpcc.compliance", field = "tpm_c", measure = tpmc), measure_from = "workload")

def _tpcb(key, engine):
    return benchmark(key, engine, "tpcb/tx", [branches], lambda i: i.branches * 0.015,
                     lambda i: {"scale-factor": i.branches}, scale = branches, headline = tps, measure_from = "workload")

def _analytic(key, engine, script):
    """TPC-H and TPC-DS: a gigabyte per scale factor, the old planning budget."""
    return benchmark(key, engine, script, [scale_factor], lambda i: i.scale_factor,
                     lambda i: {"scale-factor": i.scale_factor}, scale = scale_factor, analytics = True,
                     headline = query_geomean, query_set = True, measure_from = "workload")

def _simple(key, engine):
    return benchmark(key, engine, "simple", [], lambda i: 0, lambda i: {}, headline = qps, measure_from = "workload")

def _sql(key, engine):
    return benchmark(key, engine, "execute_sql", [sql_body], lambda i: 0, lambda i: {"sql-body": i.sql_body},
                     headline = qps, measure_from = "workload")

def _baseline(key, engine):
    return benchmark(key, engine, "baseline", [rows, load_workers], lambda i: i.rows * 256 / (1 << 30),
                     lambda i: {"rows": i.rows, "load-workers": i.load_workers}, headline = tps, measure_from = "workload")

def _banking(key, engine):
    return benchmark(key, engine, "banking", [accounts], lambda i: i.accounts * 64 / (1 << 30),
                     lambda i: {"accounts": i.accounts}, headline = tps, measure_from = "transfer")

tpcc_dedicated = _tpcc("tpcc_dedicated", dedicated)
tpcb_dedicated = _tpcb("tpcb_dedicated", dedicated)
tpcb_serverless = _tpcb("tpcb_serverless", serverless)
tpch_dedicated = _analytic("tpch_dedicated", dedicated, "tpch/tx")
tpcds_dedicated = _analytic("tpcds_dedicated", dedicated, "tpcds")
simple_dedicated = _simple("simple_dedicated", dedicated)
execute_sql_dedicated = _sql("execute_sql_dedicated", dedicated)
execute_sql_serverless = _sql("execute_sql_serverless", serverless)
baseline_dedicated = _baseline("baseline_dedicated", dedicated)
baseline_serverless = _baseline("baseline_serverless", serverless)
banking_dedicated = _banking("banking_dedicated", dedicated)
banking_serverless = _banking("banking_serverless", serverless)
