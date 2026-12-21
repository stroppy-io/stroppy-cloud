# TPC-B: the Bank teller transaction mix over a set of branches, on every
# engine of the catalog; stored procedures only where the engine has them.
# The score is the transaction rate stroppy reports.
load("@test", "input")
load("stroppy/cockroach@v0/cockroach.star", "cockroach")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/picodata@v0/picodata.star", "picodata")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/workload.star", "benchmark", "tps")
load("stroppy/ydb@v0/ydb.star", "ydb")

# -- Inputs: the old form's names --
branches = input.int("branches", min = 1, max = 100000, default = 1, facet = "scale")   # the scale factor

# A branch is 100k accounts: the old planning budget, 0.015 GB each.
def data(i):
    return i.branches * 0.015

def parameters(i):
    return {"scale-factor": i.branches}

# The measurement starts at the workload step; the load before it is a step of its own.
def tpcb_test(key, engine, script):
    return benchmark(key, engine, script, [branches], data, parameters, scale = branches,
                      headline = tps, measure_from = "workload")

tpcb = tpcb_test("tpcb", postgres, "tpcb/tx")
tpcb_procs = tpcb_test("tpcb_procs", postgres, "tpcb/procs")
tpcb_orioledb = tpcb_test("tpcb_orioledb", orioledb, "tpcb/tx")
tpcb_procs_orioledb = tpcb_test("tpcb_procs_orioledb", orioledb, "tpcb/procs")
tpcb_mysql = tpcb_test("tpcb_mysql", mysql, "tpcb/tx")
tpcb_mariadb = tpcb_test("tpcb_mariadb", mariadb, "tpcb/tx")
tpcb_cockroach = tpcb_test("tpcb_cockroach", cockroach, "tpcb/tx")
tpcb_ydb = tpcb_test("tpcb_ydb", ydb, "tpcb/tx")
tpcb_picodata = tpcb_test("tpcb_picodata", picodata, "tpcb/tx")
tpcb_procs_mysql = tpcb_test("tpcb_procs_mysql", mysql, "tpcb/procs")
tpcb_procs_mariadb = tpcb_test("tpcb_procs_mariadb", mariadb, "tpcb/procs")
tpcb_procs_cockroach = tpcb_test("tpcb_procs_cockroach", cockroach, "tpcb/procs")
