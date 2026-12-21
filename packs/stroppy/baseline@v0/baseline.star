
# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
load("@test", "input", "measure", "refusal", "refuse")
load("stroppy/cockroach@v0/cockroach.star", "cockroach")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/picodata@v0/picodata.star", "picodata")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/workload.star", "benchmark", "qps", "tps")
load("stroppy/ydb@v0/ydb.star", "ydb")

rows = input.int("rows", min = 1, default = 250000, facet = "scale")
load_workers = input.int("load_workers", min = 1, max = 1024, default = 20)

# The old planning budget of the script's population.
def data(i):
    return i.rows * 256 / (1 << 30)

def parameters(i):
    return {"rows": i.rows, "load-workers": i.load_workers}

def baseline_test(key, engine):
    return benchmark(key, engine, "baseline", [rows, load_workers], data, parameters, headline = tps, measure_from = "workload")

baseline_postgres = baseline_test("baseline_postgres", postgres)
baseline_orioledb = baseline_test("baseline_orioledb", orioledb)
baseline_mysql = baseline_test("baseline_mysql", mysql)
baseline_cockroach = baseline_test("baseline_cockroach", cockroach)
baseline_ydb = baseline_test("baseline_ydb", ydb)
baseline_mariadb = baseline_test("baseline_mariadb", mariadb)
baseline_picodata = baseline_test("baseline_picodata", picodata)
