
# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
load("@test", "input", "measure", "refusal", "refuse")
load("stroppy/cloudberry@v0/cloudberry.star", "cloudberry")
load("stroppy/cockroach@v0/cockroach.star", "cockroach")
load("stroppy/greengage@v0/greengage.star", "greengage")
load("stroppy/greenplum@v0/greenplum.star", "greenplum")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/opengpdb@v0/opengpdb.star", "opengpdb")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/picodata@v0/picodata.star", "picodata")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/workload.star", "benchmark", "qps", "tps")
load("stroppy/warehousepg@v0/warehousepg.star", "warehousepg")
load("stroppy/ydb@v0/ydb.star", "ydb")



# The old planning budget of the script's population.
def data(i):
    return 0

def parameters(i):
    return {}

def simple_test(key, engine):
    return benchmark(key, engine, "simple", [], data, parameters, headline = qps, measure_from = "workload")

simple_postgres = simple_test("simple_postgres", postgres)
simple_orioledb = simple_test("simple_orioledb", orioledb)
simple_mysql = simple_test("simple_mysql", mysql)
simple_cockroach = simple_test("simple_cockroach", cockroach)
simple_ydb = simple_test("simple_ydb", ydb)
simple_mariadb = simple_test("simple_mariadb", mariadb)
simple_picodata = simple_test("simple_picodata", picodata)
simple_greenplum = simple_test("simple_greenplum", greenplum)
simple_greengage = simple_test("simple_greengage", greengage)
simple_warehousepg = simple_test("simple_warehousepg", warehousepg)
simple_opengpdb = simple_test("simple_opengpdb", opengpdb)
simple_cloudberry = simple_test("simple_cloudberry", cloudberry)
