# pg-noop: a protocol-only server with no storage. One container on the db
# machine with the official image by digest and the legacy io_uring
# settings. Readiness does not substitute epoll for the intended mode.
# The old form never passed latency or error injection to the binary.
load("@stand", "role", "service")
load("@test", "input", "measure", "refusal", "refuse")
load("@source", "metric")
load("stroppy/std@v0/workload.star", "benchmark", "qps", "tps", "validation_steps", "sql_sections", "inject_inputs", "inject_parameters")
load("stroppy/std@v0/machines.star", "machines")

images = {"0.2.0": "registry.stroppy.io/stroppy-io/pg-noop@sha256:ac8e348c2f95d9d11aef56cb010717474b92a1fefe4010c5e3e78f23ab5a6598", "0.1.2": "registry.stroppy.io/stroppy-io/pg-noop@sha256:c35aea48379fcefadb8f06cab4e6023257f28c23f3f27855680f97e468df4f3d"}
# The scripts the old catalog gave the pg protocol; a workload refuses the others.
scripts = ["tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking", "banking/inject"]

# -- Measures beyond the run's own --
# TPC-C: the value is stroppy's compliance report's only; the series is the live New-Order rate per minute.
tpmc = measure("tpmc", unit = "tpmC", better = "higher", series = metric('sum(rate(stroppy_tx_commits_total{tx_name="new_order"}[1m])) * 60'))
score = struct(kind = "tpcc.compliance", field = "tpm_c", measure = tpmc)

# -- Inputs: the old form's names --
version = input.choice("version", images, default = "0.2.0", facet = "system")
workers = input.int("workers", min = 0, max = 1024, default = 0)     # 0: one per CPU of the machine, the server's own sizing
port    = input.int("port", min = 1024, max = 65535, default = 5432)

inputs = [version, workers, port]

# 0.1.2 answers a binary int8 with one byte and mismatches the bulk INSERT
# parameters: TPC-C reads ids back, simple bulk-inserts.
old_build = refusal("build_0_1_2", field = version)
_cannot_run_0_1_2 = ["tpcc/tx", "tpcc/procs", "simple"]

def stand(i, env, workload):
    settings = {"PGNOOP_HOST": "0.0.0.0", "PGNOOP_PORT": "%d" % i.port}
    if i.workers > 0:
        settings["PGNOOP_WORKERS"] = "%d" % i.workers
    db = role("db", count = 1)   # no disk: nothing is stored
    server = service("pg_noop", on = db, image = images[i.version], ports = [i.port], env = settings,
                     ready = ["nc", "-z", "127.0.0.1", "%d" % i.port], restart = "always",
                     security_opt = ["seccomp=unconfined"], ulimits = {"memlock": -1, "nofile": 1048576})
    return [db, server]

def client(items, i):
    for item in items:
        if type(item) == "service" and item.key == "pg_noop":
            return item
    fail("missing the pg-noop server")

# pg-noop accepts any login and needs no password; the old entry kept the
# PostgreSQL user and database.
def url(st, i):
    return "postgresql://postgres@%s:%d/postgres?sslmode=disable" % (st.pg_noop.first().ip, i.port)

def data(i):
    return 0

def parameters(script):
    def of(i):
        out = validation_steps(script)
        if script == "execute_sql":
            out["sql-body"] = sql_sections(i.sql_body)
        if script == "banking" or script == "banking/inject":
            out["accounts"] = i.accounts
        if script == "banking/inject":
            out.update(inject_parameters(i))
        if script == "baseline":
            out["rows"] = i.rows
        return out
    return of

# The 0.1.2 build answers a boolean as one byte where the driver reads two, so
# the family probe of stroppy (gp_segment_configuration) comes out true and the
# workload stops on the pg dialect as on a Greenplum-family server. With that
# build the analytical workloads take the gp dialect: it is what the server
# says it is, and nothing is stored either way. TPC-B, baseline and banking
# have no gp dialect and stop on that build with stroppy's own message.
def dialects(i):
    if i.version == "0.1.2":
        return {"tpch/tx": "gp", "tpcds": "gp"}
    return {}

def can_run(script):
    def check(i, st):
        if i.version == "0.1.2" and script in _cannot_run_0_1_2:
            refuse(old_build)
    return check

# The score and the query pass only where the old headline had them: tpmC for
# TPC-C, the query time of a single-stream pass for TPC-H and TPC-DS.
def pg_noop_test(key, script, extra):
    options = {}
    if script == "tpcc/tx" or script == "tpcc/procs":
        options["score"] = score
        options["headline"] = tpmc
    if script == "tpch/tx" or script == "tpcds":
        options["query_set"] = True
    if script.startswith("banking"):
        options["headline"] = tps
    return benchmark(key, pg_noop, script, extra, data, parameters(script),
                      measure_from = "transfer" if script.startswith("banking") else "workload",
                      can_start = can_run(script), refusals = [old_build], **options)

# -- Inputs of the population scripts, the old form's names --
accounts = input.int("accounts", min = 2, max = 100000000, default = 100, facet = "scale")   # banking
rows     = input.int("rows", min = 1, default = 250000, facet = "scale")                     # baseline
sql_body = input.text("sql_body", default = "SELECT 1")

# `subject` is the run table's name of the stand: a CEL expression over the run's inputs.
pg_noop = struct(inputs = inputs, scripts = scripts, driver = "pg", stand = stand, client = client, url = url,
                 system = "pg-noop",
                 subject = "'pg-noop ' + inputs.version", dialects = dialects)

tpcc = pg_noop_test("tpcc", "tpcc/tx", [])
tpcc_procs = pg_noop_test("tpcc_procs", "tpcc/procs", [])
tpcb = pg_noop_test("tpcb", "tpcb/tx", [])
tpcb_procs = pg_noop_test("tpcb_procs", "tpcb/procs", [])
tpch = pg_noop_test("tpch", "tpch/tx", [])
tpcds = pg_noop_test("tpcds", "tpcds", [])
simple = pg_noop_test("simple", "simple", [])
execute_sql = pg_noop_test("execute_sql", "execute_sql", [sql_body])
baseline = pg_noop_test("baseline", "baseline", [rows])
banking = pg_noop_test("banking", "banking", [accounts])
# The fault needs the Macavity extension in the server; the launch names it.
banking_inject = pg_noop_test("banking_inject", "banking/inject", [accounts] + inject_inputs)
