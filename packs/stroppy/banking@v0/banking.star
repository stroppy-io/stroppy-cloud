
# The banking invariants: transfers between accounts, then the verify step checks that money and account tokens still add up. The catalog gives it to every engine but CockroachDB, which has no ROLLUP.
load("@test", "input", "measure", "refusal", "refuse")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/picodata@v0/picodata.star", "picodata")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/workload.star", "benchmark", "qps", "tps")
load("stroppy/ydb@v0/ydb.star", "ydb")

accounts = input.int("accounts", min = 2, max = 100000000, default = 100, facet = "scale")

# The old planning budget of the script's population.
def data(i):
    return i.accounts * 64 / (1 << 30)

def parameters(i):
    return {"accounts": i.accounts}

def banking_test(key, engine):
    return benchmark(key, engine, "banking", [accounts], data, parameters, headline = tps, measure_from = "transfer")

banking_postgres = banking_test("banking_postgres", postgres)
banking_orioledb = banking_test("banking_orioledb", orioledb)
banking_mysql = banking_test("banking_mysql", mysql)
banking_ydb = banking_test("banking_ydb", ydb)
banking_mariadb = banking_test("banking_mariadb", mariadb)
banking_picodata = banking_test("banking_picodata", picodata)
