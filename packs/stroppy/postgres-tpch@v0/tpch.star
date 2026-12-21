# TPC-H: twenty-two decision-support queries over a scale factor, on every
# engine of the catalog (Picodata 25.3 refuses the load). YDB and Picodata
# take the legacy pass only: they have no generated query streams. The
# Greenplum family runs every mode: stroppy 6.7 keeps orders and lineitem as
# heap tables there, so the refresh functions delete from them. The legacy pass
# runs the workload step for a duration; a named mode owns its schedule
# and takes no duration or VUs: power runs the single-stream test once,
# throughput the multi-stream test once, full both twice; their query-only
# variants skip the refresh functions, and qualification compares the
# answers at scale factor 1. Stroppy reports
# QphH@SF (tpch.benchmark) only for an eligible full run at a standard scale
# factor; the other modes and an incomplete run record no score.
load("@test", "input", "measure", "refusal", "refuse", "hw_class")
load("@source", "metric")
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
load("stroppy/std@v0/workload.star", "benchmark", "query_geomean")
load("stroppy/warehousepg@v0/warehousepg.star", "warehousepg")
load("stroppy/ydb@v0/ydb.star", "ydb")

# -- Inputs: the old form's names --
scale_factor = input.float("scale_factor", min = 0.001, max = 10000, default = 1.0, facet = "scale")
streams_in = input.int("streams", min = 0, max = 256, default = 0, facet = "workload")   # 0: the TPC-H minimum for the scale factor

# -- Measures beyond the run's own --
# The value is stroppy's report's only; the series is the live query rate per hour it stands on.
qphh = measure("qphh", unit = "QphH", better = "higher", series = metric("sum(stroppy_queries_per_second{}) * 3600"))
power_seconds = measure("power_seconds", unit = "s", better = "lower")  # the power test of the selected run
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")
# No placeholders: the publication check reads each test's refusals against every
# refuse() of the package, and the legacy test declares none.
streams_too_few = refusal("streams_too_few", field = streams_in)
ineligible_scale = refusal("ineligible_scale", field = scale_factor)

# TPC-H 5.3.4: the fewest throughput streams a standard scale factor takes —
# stroppy's own table, and 0 for any other scale factor, which sets no
# minimum and reports no QphH@SF.
_min_streams = [[1, 2], [10, 3], [30, 4], [100, 5], [300, 6], [1000, 7], [3000, 8], [10000, 9], [30000, 10], [100000, 11]]

def min_streams(sf):
    for row in _min_streams:
        if sf == row[0]:
            return row[1]
    return 0

# The sessions a named mode opens, as the old tuning sized the pool: the
# streams of the throughput test and its refresh session, one worker for power.
def sessions(i, mode):
    if mode.startswith("throughput") or mode == "full":
        return i.streams + 1 if i.streams > 0 else _max(1, min_streams(i.scale_factor)) + 1
    return 1

def _max(a, b):
    return a if a >= b else b

# A gigabyte per scale factor: the old planning budget.
def data(i):
    return i.scale_factor

# The seconds of the selected run's tests, from stroppy's benchmark report.
def phase_seconds(data):
    for payload in data.get("workload_reports", []):
        if payload["kind"] == "tpch.benchmark" and payload["schema"] == 1 and payload["status"] == "ok":
            report = payload["data"]
            out = {}
            for run in report.get("runs", []):
                if report.get("selected_run") != None and run.get("number") != report["selected_run"]:
                    continue
                for phase, m in (("power", power_seconds), ("throughput", throughput_seconds)):
                    test = run.get(phase)
                    if test != None and test.get("complete") and test.get("measurement_seconds") != None:
                        out[m] = test["measurement_seconds"]
            return out
    return {}

phases = struct(measures = [power_seconds, throughput_seconds], values = phase_seconds)

# The full benchmark reports QphH@SF at a standard scale factor only; the
# streams of a named mode are at least the scale factor's minimum.
def can_start_named(i, st, mode):
    least = min_streams(i.scale_factor)
    if mode == "full" and least == 0:
        refuse(ineligible_scale)
    if least > 0 and i.streams > 0 and i.streams < least:
        refuse(streams_too_few)

# -- The tests --
def legacy(key, engine):
    """The legacy pass: the workload step for a duration, answers validated first."""
    return benchmark(key, engine, "tpch/tx", [scale_factor], data, lambda i: {"scale-factor": i.scale_factor},
                      scale = scale_factor, analytics = True, headline = query_geomean, query_set = True,
                      measure_from = "workload")

def named(key, engine, mode):
    """A named mode: one invocation loads and runs the mode's schedule."""
    score = struct(kind = "tpch.benchmark", field = "qphh_at_size", measure = qphh)
    lead = qphh if mode == "full" else (throughput_seconds if mode.startswith("throughput") else query_geomean)
    return benchmark(key, engine, "tpch/tx", [scale_factor, streams_in], data,
                      lambda i: {"mode": mode, "scale-factor": i.scale_factor} | ({} if i.streams == 0 else {"streams": i.streams}),
                      scale = scale_factor, analytics = True, scheduled = True, score = score,
                      workers = lambda i: sessions(i, mode), headline = lead, query_set = True, extra = phases,
                      can_start = lambda i, st: can_start_named(i, st, mode),
                      refusals = [streams_too_few, ineligible_scale], mode = mode)

# Picodata at SF 0.1 and one query at a time: under auto tuning its motion
# rows are the rows of lineitem, and the small machine holds that many for
# one query, as the old form's own refusal says.
picodata_scale = input.float("scale_factor", min = 0.001, default = 0.1, facet = "scale")

def on_picodata(engine):
    """The legacy pass on Picodata, on the scale and load its small machines hold."""
    return benchmark("tpch_picodata", engine, "tpch/tx", [picodata_scale], data,
                     lambda i: {"scale-factor": i.scale_factor}, scale = picodata_scale, analytics = True,
                     headline = query_geomean, query_set = True, measure_from = "workload", vus_default = 1, vus_max = 4)

tpch = legacy("tpch", postgres)
tpch_power = named("tpch_power", postgres, "power")
tpch_throughput = named("tpch_throughput", postgres, "throughput")
tpch_full = named("tpch_full", postgres, "full")
tpch_power_queries = named("tpch_power_queries", postgres, "power-query-only")
tpch_throughput_queries = named("tpch_throughput_queries", postgres, "throughput-query-only")
tpch_qualification = named("tpch_qualification", postgres, "qualification")
tpch_orioledb = legacy("tpch_orioledb", orioledb)
tpch_power_orioledb = named("tpch_power_orioledb", orioledb, "power")
tpch_throughput_orioledb = named("tpch_throughput_orioledb", orioledb, "throughput")
tpch_full_orioledb = named("tpch_full_orioledb", orioledb, "full")
tpch_power_queries_orioledb = named("tpch_power_queries_orioledb", orioledb, "power-query-only")
tpch_throughput_queries_orioledb = named("tpch_throughput_queries_orioledb", orioledb, "throughput-query-only")
tpch_qualification_orioledb = named("tpch_qualification_orioledb", orioledb, "qualification")
tpch_mysql = legacy("tpch_mysql", mysql)
tpch_power_mysql = named("tpch_power_mysql", mysql, "power")
tpch_throughput_mysql = named("tpch_throughput_mysql", mysql, "throughput")
tpch_full_mysql = named("tpch_full_mysql", mysql, "full")
tpch_power_queries_mysql = named("tpch_power_queries_mysql", mysql, "power-query-only")
tpch_throughput_queries_mysql = named("tpch_throughput_queries_mysql", mysql, "throughput-query-only")
tpch_qualification_mysql = named("tpch_qualification_mysql", mysql, "qualification")
tpch_mariadb = legacy("tpch_mariadb", mariadb)
tpch_power_mariadb = named("tpch_power_mariadb", mariadb, "power")
tpch_throughput_mariadb = named("tpch_throughput_mariadb", mariadb, "throughput")
tpch_full_mariadb = named("tpch_full_mariadb", mariadb, "full")
tpch_power_queries_mariadb = named("tpch_power_queries_mariadb", mariadb, "power-query-only")
tpch_throughput_queries_mariadb = named("tpch_throughput_queries_mariadb", mariadb, "throughput-query-only")
tpch_qualification_mariadb = named("tpch_qualification_mariadb", mariadb, "qualification")
tpch_cockroach = legacy("tpch_cockroach", cockroach)
tpch_power_cockroach = named("tpch_power_cockroach", cockroach, "power")
tpch_throughput_cockroach = named("tpch_throughput_cockroach", cockroach, "throughput")
tpch_full_cockroach = named("tpch_full_cockroach", cockroach, "full")
tpch_power_queries_cockroach = named("tpch_power_queries_cockroach", cockroach, "power-query-only")
tpch_throughput_queries_cockroach = named("tpch_throughput_queries_cockroach", cockroach, "throughput-query-only")
tpch_qualification_cockroach = named("tpch_qualification_cockroach", cockroach, "qualification")
tpch_ydb = legacy("tpch_ydb", ydb)
tpch_picodata = on_picodata(picodata)
tpch_greenplum = legacy("tpch_greenplum", greenplum)
tpch_greengage = legacy("tpch_greengage", greengage)
tpch_warehousepg = legacy("tpch_warehousepg", warehousepg)
tpch_opengpdb = legacy("tpch_opengpdb", opengpdb)
tpch_cloudberry = legacy("tpch_cloudberry", cloudberry)
tpch_power_greenplum = named("tpch_power_greenplum", greenplum, "power")
tpch_throughput_greenplum = named("tpch_throughput_greenplum", greenplum, "throughput")
tpch_full_greenplum = named("tpch_full_greenplum", greenplum, "full")
tpch_power_queries_greenplum = named("tpch_power_queries_greenplum", greenplum, "power-query-only")
tpch_throughput_queries_greenplum = named("tpch_throughput_queries_greenplum", greenplum, "throughput-query-only")
tpch_qualification_greenplum = named("tpch_qualification_greenplum", greenplum, "qualification")
tpch_power_greengage = named("tpch_power_greengage", greengage, "power")
tpch_throughput_greengage = named("tpch_throughput_greengage", greengage, "throughput")
tpch_full_greengage = named("tpch_full_greengage", greengage, "full")
tpch_power_queries_greengage = named("tpch_power_queries_greengage", greengage, "power-query-only")
tpch_throughput_queries_greengage = named("tpch_throughput_queries_greengage", greengage, "throughput-query-only")
tpch_qualification_greengage = named("tpch_qualification_greengage", greengage, "qualification")
tpch_power_warehousepg = named("tpch_power_warehousepg", warehousepg, "power")
tpch_throughput_warehousepg = named("tpch_throughput_warehousepg", warehousepg, "throughput")
tpch_full_warehousepg = named("tpch_full_warehousepg", warehousepg, "full")
tpch_power_queries_warehousepg = named("tpch_power_queries_warehousepg", warehousepg, "power-query-only")
tpch_throughput_queries_warehousepg = named("tpch_throughput_queries_warehousepg", warehousepg, "throughput-query-only")
tpch_qualification_warehousepg = named("tpch_qualification_warehousepg", warehousepg, "qualification")
tpch_power_opengpdb = named("tpch_power_opengpdb", opengpdb, "power")
tpch_throughput_opengpdb = named("tpch_throughput_opengpdb", opengpdb, "throughput")
tpch_full_opengpdb = named("tpch_full_opengpdb", opengpdb, "full")
tpch_power_queries_opengpdb = named("tpch_power_queries_opengpdb", opengpdb, "power-query-only")
tpch_throughput_queries_opengpdb = named("tpch_throughput_queries_opengpdb", opengpdb, "throughput-query-only")
tpch_qualification_opengpdb = named("tpch_qualification_opengpdb", opengpdb, "qualification")
tpch_power_cloudberry = named("tpch_power_cloudberry", cloudberry, "power")
tpch_throughput_cloudberry = named("tpch_throughput_cloudberry", cloudberry, "throughput")
tpch_full_cloudberry = named("tpch_full_cloudberry", cloudberry, "full")
tpch_power_queries_cloudberry = named("tpch_power_queries_cloudberry", cloudberry, "power-query-only")
tpch_throughput_queries_cloudberry = named("tpch_throughput_queries_cloudberry", cloudberry, "throughput-query-only")
tpch_qualification_cloudberry = named("tpch_qualification_cloudberry", cloudberry, "qualification")
