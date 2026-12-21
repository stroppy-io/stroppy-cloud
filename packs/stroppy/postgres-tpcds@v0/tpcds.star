# TPC-DS: ninety-nine decision-support queries over a scale factor, on every
# engine of the catalog but CockroachDB, which has no ROLLUP. YDB and the
# Greenplum family take the legacy pass only; Picodata loads and runs no
# query, as the old catalog limited it. The legacy pass validates the answers and runs the workload step for a
# duration; the queries mode runs the query streams once; the benchmark
# sequence loads, then runs the power, two throughput and two maintenance
# tests, and reports QphDS@SF (tpcds.benchmark) when its sequence is valid.
# The benchmark needs an even number of streams, four at the least: refused
# here before anything is bound, as stroppy refuses it at define time.
load("@test", "input", "measure", "refusal", "refuse", "hw_class")
load("@source", "metric")
load("stroppy/cloudberry@v0/cloudberry.star", "cloudberry")
load("stroppy/greengage@v0/greengage.star", "greengage")
load("stroppy/greenplum@v0/greenplum.star", "greenplum")
load("stroppy/mysql@v0/mariadb.star", "mariadb")
load("stroppy/mysql@v0/mysql.star", "mysql")
load("stroppy/opengpdb@v0/opengpdb.star", "opengpdb")
load("stroppy/orioledb@v0/orioledb.star", "orioledb")
load("stroppy/picodata@v0/picodata.star", "picodata")
load("stroppy/postgres@v0/postgres.star", "postgres")
load("stroppy/std@v0/workload.star", "benchmark", "load_duration", "query_geomean")
load("stroppy/warehousepg@v0/warehousepg.star", "warehousepg")
load("stroppy/ydb@v0/ydb.star", "ydb")

# -- Inputs: the old form's names --
scale_factor = input.float("scale_factor", min = 0.001, max = 10000, default = 1.0, facet = "scale")
query_streams = input.int("streams", min = 1, max = 256, default = 1, facet = "workload")           # the queries mode
benchmark_streams = input.int("streams", min = 2, max = 256, default = 4, facet = "workload")     # the benchmark: even, at least 4

# -- Measures beyond the run's own --
# The value is stroppy's report's only; the series is the live query rate per hour it stands on.
qphds = measure("qphds", unit = "QphDS", better = "higher", series = metric("sum(stroppy_queries_per_second{}) * 3600"))
power_seconds = measure("power_seconds", unit = "s", better = "lower")
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")   # both throughput tests
maintenance_seconds = measure("maintenance_seconds", unit = "s", better = "lower") # both maintenance tests
benchmark_streams_shape = refusal("benchmark_streams_shape", field = benchmark_streams)

# The fixed dimensions survive a fractional scale: a quarter of a gigabyte at the least.
def data(i):
    return i.scale_factor if i.scale_factor > 0.25 else 0.25

# The seconds of the benchmark's tests, from stroppy's report.
def test_seconds(data):
    for payload in data.get("workload_reports", []):
        if payload["kind"] == "tpcds.benchmark" and payload["schema"] == 1 and payload["status"] == "ok":
            out = {}
            for test in payload["data"].get("phases", []):
                if test.get("status") != "completed":
                    continue
                m = power_seconds if test["name"] == "power" else (throughput_seconds if test["name"].startswith("throughput") else (maintenance_seconds if test["name"].startswith("maintenance") else None))
                if m != None:
                    out[m] = out.get(m, 0) + test["seconds"]
            return out
    return {}

tests = struct(measures = [power_seconds, throughput_seconds, maintenance_seconds], values = test_seconds)

def can_benchmark(i, st):
    if i.streams % 2 != 0 or i.streams < 4:
        refuse(benchmark_streams_shape)

# -- The tests --
def legacy(key, engine):
    """The legacy pass: answers validated, then the workload step for a duration."""
    return benchmark(key, engine, "tpcds", [scale_factor], data, lambda i: {"scale-factor": i.scale_factor},
                      scale = scale_factor, analytics = True, headline = query_geomean, query_set = True,
                      measure_from = "workload")

def load_only(key, engine):
    """The load alone, as the old catalog limited Picodata: its TPC-DS runs no query."""
    return benchmark(key, engine, "tpcds", [scale_factor], data,
                     lambda i: {"scale-factor": i.scale_factor, "no-steps": "validate_answers,workload"},
                     scale = scale_factor, analytics = True, headline = load_duration)

def queries(key, engine):
    """The query streams, once: the workload step of the queries mode for a duration."""
    return benchmark(key, engine, "tpcds", [scale_factor, query_streams], data,
                      lambda i: {"mode": "queries", "scale-factor": i.scale_factor, "streams": i.streams},
                      scale = scale_factor, analytics = True, headline = query_geomean, query_set = True,
                      measure_from = "workload", mode = "queries")

def benchmark_sequence(key, engine):
    """The benchmark sequence: one invocation, stroppy owns the schedule."""
    score = struct(kind = "tpcds.benchmark", field = "qphds_at_sf", measure = qphds)
    return benchmark(key, engine, "tpcds", [scale_factor, benchmark_streams], data,
                      lambda i: {"mode": "benchmark", "scale-factor": i.scale_factor, "streams": i.streams},
                      scale = scale_factor, analytics = True, scheduled = True, score = score,
                      workers = lambda i: i.streams, headline = qphds, query_set = True, extra = tests,
                      can_start = can_benchmark, refusals = [benchmark_streams_shape], mode = "benchmark")

tpcds = legacy("tpcds", postgres)
tpcds_queries = queries("tpcds_queries", postgres)
tpcds_benchmark = benchmark_sequence("tpcds_benchmark", postgres)
tpcds_orioledb = legacy("tpcds_orioledb", orioledb)
tpcds_queries_orioledb = queries("tpcds_queries_orioledb", orioledb)
tpcds_benchmark_orioledb = benchmark_sequence("tpcds_benchmark_orioledb", orioledb)
tpcds_mysql = legacy("tpcds_mysql", mysql)
tpcds_queries_mysql = queries("tpcds_queries_mysql", mysql)
tpcds_benchmark_mysql = benchmark_sequence("tpcds_benchmark_mysql", mysql)
tpcds_mariadb = legacy("tpcds_mariadb", mariadb)
tpcds_queries_mariadb = queries("tpcds_queries_mariadb", mariadb)
tpcds_benchmark_mariadb = benchmark_sequence("tpcds_benchmark_mariadb", mariadb)
tpcds_ydb = legacy("tpcds_ydb", ydb)
tpcds_picodata = load_only("tpcds_picodata", picodata)
tpcds_greenplum = legacy("tpcds_greenplum", greenplum)
tpcds_greengage = legacy("tpcds_greengage", greengage)
tpcds_warehousepg = legacy("tpcds_warehousepg", warehousepg)
tpcds_opengpdb = legacy("tpcds_opengpdb", opengpdb)
tpcds_cloudberry = legacy("tpcds_cloudberry", cloudberry)
tpcds_queries_greenplum = queries("tpcds_queries_greenplum", greenplum)
tpcds_benchmark_greenplum = benchmark_sequence("tpcds_benchmark_greenplum", greenplum)
tpcds_queries_greengage = queries("tpcds_queries_greengage", greengage)
tpcds_benchmark_greengage = benchmark_sequence("tpcds_benchmark_greengage", greengage)
tpcds_queries_warehousepg = queries("tpcds_queries_warehousepg", warehousepg)
tpcds_benchmark_warehousepg = benchmark_sequence("tpcds_benchmark_warehousepg", warehousepg)
tpcds_queries_opengpdb = queries("tpcds_queries_opengpdb", opengpdb)
tpcds_benchmark_opengpdb = benchmark_sequence("tpcds_benchmark_opengpdb", opengpdb)
tpcds_queries_cloudberry = queries("tpcds_queries_cloudberry", cloudberry)
tpcds_benchmark_cloudberry = benchmark_sequence("tpcds_benchmark_cloudberry", cloudberry)
