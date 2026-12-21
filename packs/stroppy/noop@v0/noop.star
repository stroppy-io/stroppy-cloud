# The plain noop of the old catalog: nothing is deployed, stroppy's own
# generator is the driver and the runner is the whole stand. This is not
# pg-noop, the PostgreSQL-protocol server that measures the driver side
# against io_uring: a different database and a different measurement.
load("@test", "input")
load("stroppy/std@v0/workload.star", "benchmark", "tps", "validation_steps", "inject_inputs", "inject_parameters", "sql_sections")

# The scripts the old catalog gave the noop protocol; a workload refuses the others.
scripts = ["tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking", "banking/inject"]

def stand(i, env, workload):
    """Nothing to deploy: the runner the workload declares is the stand."""
    return []

def client(items, i):
    return None

def url(st, i):
    return "noop://localhost"

noop = struct(inputs = [], scripts = scripts, driver = "noop", stand = stand, client = client, url = url, subject = "'noop'")

# The noop driver writes nothing it could read back: the steps that validate
# what the load wrote are skipped, as the old compiler did.

# -- Inputs beyond the shared schedule --
warehouses  = input.int("warehouses", min = 1, max = 100000, default = 1, facet = "scale")    # TPC-C
branches    = input.int("scale_factor", min = 1, max = 100000, default = 1, facet = "scale")   # TPC-B
tpch_scale  = input.float("scale_factor", min = 0.001, max = 10000, default = 1.0, facet = "scale")   # TPC-H, TPC-DS
rows        = input.int("rows", min = 1, default = 250000, facet = "scale")                    # baseline
b_workers   = input.int("load_workers", min = 1, default = 20)                # baseline
sql_body    = input.text("sql_body", default = "SELECT 1")
accounts    = input.int("accounts", min = 2, max = 100000000, default = 100, facet = "scale")   # banking

def params(script, extra):
    return lambda i: validation_steps(script) | extra(i)

tpcc       = benchmark("tpcc", noop, "tpcc/tx", [warehouses], lambda i: 0,
                       params("tpcc/tx", lambda i: {"scale-factor": i.warehouses}), measure_from = "workload")
tpcc_procs = benchmark("tpcc_procs", noop, "tpcc/procs", [warehouses], lambda i: 0,
                       params("tpcc/procs", lambda i: {"scale-factor": i.warehouses}), measure_from = "workload")
tpcb       = benchmark("tpcb", noop, "tpcb/tx", [branches], lambda i: 0,
                       params("tpcb/tx", lambda i: {"scale-factor": i.scale_factor}), measure_from = "workload")
tpcb_procs = benchmark("tpcb_procs", noop, "tpcb/procs", [branches], lambda i: 0,
                       params("tpcb/procs", lambda i: {"scale-factor": i.scale_factor}), measure_from = "workload")
tpch       = benchmark("tpch", noop, "tpch/tx", [tpch_scale], lambda i: 0,
                       params("tpch/tx", lambda i: {"scale-factor": i.scale_factor}), measure_from = "workload")
tpcds      = benchmark("tpcds", noop, "tpcds", [tpch_scale], lambda i: 0,
                       params("tpcds", lambda i: {"scale-factor": i.scale_factor}), measure_from = "workload")
simple     = benchmark("simple", noop, "simple", [], lambda i: 0, lambda i: {}, measure_from = "workload")
baseline   = benchmark("baseline", noop, "baseline", [rows, b_workers], lambda i: 0,
                       lambda i: {"rows": i.rows, "load-workers": i.load_workers}, measure_from = "workload")
execute_sql = benchmark("execute_sql", noop, "execute_sql", [sql_body], lambda i: 0,
                        lambda i: {"sql-body": sql_sections(i.sql_body)}, measure_from = "workload")
# One invocation, as the old noop run: there is nothing to load before the transfers.
banking    = benchmark("banking", noop, "banking", [accounts], lambda i: 0,
                       params("banking", lambda i: {"accounts": i.accounts}), headline = tps, measure_from = "transfer")
banking_inject = benchmark("banking_inject", noop, "banking/inject", [accounts] + inject_inputs, lambda i: 0,
                           params("banking/inject", lambda i: {"accounts": i.accounts} | inject_parameters(i)), headline = tps, measure_from = "transfer")
