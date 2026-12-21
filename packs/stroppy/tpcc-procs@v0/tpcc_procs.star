# TPC-C, the business logic in stored procedures. The catalog gives the
# procedure dialect to PostgreSQL, MySQL, MariaDB and CockroachDB only: YDB and
# Picodata have no procedures, and the Greenplum family runs analytics.
# tpmC comes from stroppy's compliance report, as for the raw-transaction
# TPC-C; a run whose terminal population is not ten per warehouse is not
# compliant and carries a score without a verdict.
load("@test", "input", "measure")
load("@source", "metric")
load("stroppy/cockroach@v0/cockroach.star", "cockroach")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/workload.star", "benchmark")

warehouses = input.int("warehouses", min = 1, max = 100000, default = 1, facet = "scale")   # the scale factor
# The value is stroppy's report's only; the series is the live New-Order rate per minute it stands on.
tpmc = measure("tpmc", unit = "tpmC", better = "higher", series = metric('sum(rate(stroppy_tx_commits_total{tx_name="new_order"}[1m])) * 60'))
score = struct(kind = "tpcc.compliance", field = "tpm_c", measure = tpmc)

# The old planning budget: 0.1 GB a warehouse.
def data(i):
    return i.warehouses * 0.1

def parameters(i):
    return {"scale-factor": i.warehouses}

# The measurement starts at the workload step; the load before it is a step of its own.
def procs(key, engine):
    return benchmark(key, engine, "tpcc/procs", [warehouses], data, parameters, scale = warehouses,
                      headline = tpmc, score = score, measure_from = "workload")

tpcc_procs_postgres = procs("tpcc_procs_postgres", postgres)
tpcc_procs_orioledb = procs("tpcc_procs_orioledb", orioledb)
tpcc_procs_mysql = procs("tpcc_procs_mysql", mysql)
tpcc_procs_cockroach = procs("tpcc_procs_cockroach", cockroach)
tpcc_procs_mariadb = procs("tpcc_procs_mariadb", mariadb)
