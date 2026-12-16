# TPC-DS on a LakeHouse over S3 (the methodology's LakeHouse scenario).
#
# stroppy loads the 24 tables as Parquet into the storage and commits them to
# the Iceberg catalog (`tpcds/s3`), then runs the benchmark sequence on the
# engine: power, throughput 1, maintenance 1, throughput 2, maintenance 2
# (`tpcds --benchmark=true`). The load is a separate invocation, so stroppy
# withholds QphDS@SF (`sequence_valid` false): the measures are the phases'
# durations.
load("@stand", "link", "role")
load("@test", "failure", "file", "hw_class", "input", "measure", "minutes", "rank", "rule", "step", "test")
load("@ui", "grid", "pages", "section", "stat", "table")
load("@source", "cel")
load("stroppy/std@v0/workload.star", "STROPPY")
load("stroppy/std@v0/pages.star", "cols")
load("stroppy/std@v0/runs.star", "runs")
load("stroppy/s3@v0/s3.star", "AWS_ENV", "ENDPOINT", "s3")
load("stroppy/minio@v0/minio.star", "minio")
load("stroppy/ceph@v0/ceph.star", "ceph")
load("stroppy/garage@v0/garage.star", "garage")
load("stroppy/seaweedfs@v0/seaweedfs.star", "seaweedfs")
load("stroppy/lakehouse@v0/lakehouse.star", "lakehouse")

OUT = "/out"
_storages = {"ceph": ceph, "garage": garage, "minio": minio, "seaweedfs": seaweedfs}

storage = input.choice("storage", sorted(_storages.keys()), default = "minio")
scale_factor = input.float("scale_factor", min = 0.01, max = 3000, default = 10)
streams = input.int("streams", min = 4, max = 64, default = 4,
                    rules = [rule("root.streams % 2 == 0", "streams_even")])

step_load = step("load", expected = minutes(30), progress = STROPPY.progress)
step_benchmark = step("benchmark", expected = minutes(60), progress = STROPPY.progress)

loaded_rows = measure("loaded_rows", unit = "none", better = "higher")
write_seconds = measure("write_seconds", unit = "s", better = "lower")
loaded_bytes = measure("loaded_bytes", unit = "bytes", better = "higher")
power_seconds = measure("power_seconds", unit = "s", better = "lower")
throughput_seconds = measure("throughput_seconds", unit = "s", better = "lower")
maintenance_seconds = measure("maintenance_seconds", unit = "s", better = "lower")

load_report = file("load_report")
benchmark_report = file("benchmark_report")

workload_failed = failure("workload_failed")
report_missing = failure("report_missing", params = ["file"])
report_incomplete = failure("report_incomplete", params = ["file", "reason"])

def _names(by_key):
    return "{" + ", ".join(["'%s': '%s'" % (k, v) for k, v in sorted(by_key.items())]) + "}"

# The stand as the run table names it: storage, catalog and engine.
_subject = "%s[root.storage] + ' · ' + %s[root.catalog] + ' · ' + %s[root.engine]" % (
    _names({k: v.name for k, v in _storages.items()}), _names(lakehouse.names), _names(lakehouse.names))

def _stand(i, env):
    engines = lakehouse.engine_role()
    runner = role("runner", size = "xl", mem = "highcpu", generator = True)
    store = s3.stand(_storages[i.storage], i, [engines, runner])
    query = lakehouse.stand(i, engines, store.balancers["engine"])
    return [engines, runner] + store.items + query.items + [link(runner, query.query)]

def _contribution(report, kind):
    for c in report.get("workload_reports", []):
        if c.get("kind") == kind and c.get("status") == "ok":
            return c.get("data")
    return None

# Planned durations grow with the scale: on 16-vCPU nodes SF 10 loaded in
# 12 minutes and the power phase alone ran about 20.
def load_expected(sf):
    return minutes(_max(30, int(sf * 3)))

def benchmark_expected(sf, streams):
    return minutes(_max(60, int(sf * 3 * (1 + streams))))

def _max(a, b):
    return a if a > b else b

def _stroppy(ctx, st, args, name, step, expected):
    runner = st.runner.first()
    args = args + ["--report-file", OUT + "/" + name]
    files = {}
    # Stroppy reads its exporter from a config file: the collector of the
    # generator, so its progress reaches the platform's store.
    endpoint = ctx.collector(runner).endpoint
    if endpoint != "":
        args += ["-f", runs.CONFIG_FILE]
        files[runs.CONFIG_FILE] = json.encode(runs.config_file({"seed": None}, None, runs.otlp_export(endpoint)))
    result = ctx.container(runner, STROPPY.image, args = args, env = AWS_ENV, out = OUT, files = files, step = step,
                           expected = expected)
    read = ctx.file.read(runner, result.out + "/" + name) if result.out else None
    if read == None or not read.ok:
        if not result.ok:
            ctx.fail(workload_failed, cause = result)
        ctx.fail(report_missing, file = name)
    if not result.ok:
        ctx.fail(workload_failed, cause = result)
    return runner, result, json.decode(read.text)

def load_values(data):
    """The load's measures from stroppy's tpcds.s3_load contribution: what
    was written to the storage and how long writing it took."""
    return {loaded_rows: data["total_rows"], loaded_bytes: data["total_bytes"], write_seconds: data["write_seconds"]}

def benchmark_values(data):
    """The sequence's measures from stroppy's tpcds.benchmark contribution:
    its T_PT, T_TT and T_DM are in hours."""
    hour = 3600.0
    return {power_seconds: data["t_pt"] * hour, throughput_seconds: data["t_tt"] * hour,
            maintenance_seconds: data["t_dm"] * hour}

def _run(ctx, i, st):
    sf = str(i.scale_factor)
    runner, result, report = _stroppy(ctx, st, [
        "run", "tpcds/s3", "--catalog-uri", lakehouse.catalog_uri(st), "--warehouse", lakehouse.warehouse,
        "--s3-endpoint", ENDPOINT, "--scale-factor", sf,
    ], "load.json", step_load, load_expected(i.scale_factor))
    data = _contribution(report, "tpcds.s3_load")
    if data == None or len(data.get("tables", [])) != 24 or data.get("total_rows", 0) <= 0:
        ctx.fail(report_incomplete, file = "load.json", reason = "tables")
    ctx.save(load_report, m = runner, path = result.out + "/load.json")
    ctx.record(load_values(data))

    runner, result, report = _stroppy(ctx, st, [
        "run", "tpcds", "-d", "trino", "-D", "url=" + lakehouse.trino_url(st), "--scale-factor", sf,
        "--benchmark=true", "--streams", str(i.streams), "--refresh-set", "1",
    ], "benchmark.json", step_benchmark, benchmark_expected(i.scale_factor, i.streams))
    data = _contribution(report, "tpcds.benchmark")
    if data == None or [p["status"] for p in data.get("phases", []) if p.get("status") != "completed"]:
        ctx.fail(report_incomplete, file = "benchmark.json", reason = "phases")
    ctx.save(benchmark_report, m = runner, path = result.out + "/benchmark.json")
    ctx.record(benchmark_values(data))

tpcds = test(
    "tpcds",
    inputs = [storage, scale_factor, streams] + lakehouse.inputs + s3.inputs,
    stand = _stand,
    steps = [step_load, step_benchmark],
    measures = [loaded_rows, loaded_bytes, write_seconds, power_seconds, throughput_seconds, maintenance_seconds],
    files = [load_report, benchmark_report],
    failures = [workload_failed, report_missing, report_incomplete],
    run = _run,
    pages = pages(
        row = {cols.subject: fmt("stand", subject = cel(_subject)), cols.result: grid(stat(power_seconds.value()), stat(throughput_seconds.value()))},
        results = section("results", grid(stat(power_seconds.value()), stat(throughput_seconds.value()),
                                          stat(maintenance_seconds.value()), stat(write_seconds.value()),
                                          stat(loaded_rows.value())),
                          table(benchmark_report.at("$.workload_reports[?(@.kind=='tpcds.benchmark')].data.phases[*]"),
                                columns = ["name", "status", "seconds"]))),
    ranks = [rank("power", power_seconds, aggregate = "best",
                  compare_by = [scale_factor, streams] + lakehouse.inputs, partition = [hw_class()])],
)
