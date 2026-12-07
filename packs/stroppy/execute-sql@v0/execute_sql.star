
# Arbitrary SQL as the workload: the body's `--= name` sections are the queries stroppy runs; a body without a named section is refused here, as stroppy refuses it at define time. Every engine of the catalog runs it.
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

body = input.text("sql_body", default = "--= probe\nSELECT 1;")
no_section = refusal("no_named_section", field = body)

# The old planning budget of the script's population.
def data(i):
    return 0

def parameters(i):
    return {"sql-body": i.sql_body}

# stroppy refuses a body without a named section at define time; refused here, before anything is bound.
def check(i, st):
    if not "--= " in i.sql_body:
        refuse(no_section)

def execute_sql_test(key, engine):
    return benchmark(key, engine, "execute_sql", [body], data, parameters, headline = qps, measure_from = "workload", can_start = check, refusals = [no_section])

execute_sql_postgres = execute_sql_test("execute_sql_postgres", postgres)
execute_sql_orioledb = execute_sql_test("execute_sql_orioledb", orioledb)
execute_sql_mysql = execute_sql_test("execute_sql_mysql", mysql)
execute_sql_cockroach = execute_sql_test("execute_sql_cockroach", cockroach)
execute_sql_ydb = execute_sql_test("execute_sql_ydb", ydb)
execute_sql_mariadb = execute_sql_test("execute_sql_mariadb", mariadb)
execute_sql_picodata = execute_sql_test("execute_sql_picodata", picodata)
execute_sql_greenplum = execute_sql_test("execute_sql_greenplum", greenplum)
execute_sql_greengage = execute_sql_test("execute_sql_greengage", greengage)
execute_sql_warehousepg = execute_sql_test("execute_sql_warehousepg", warehousepg)
execute_sql_opengpdb = execute_sql_test("execute_sql_opengpdb", opengpdb)
execute_sql_cloudberry = execute_sql_test("execute_sql_cloudberry", cloudberry)
