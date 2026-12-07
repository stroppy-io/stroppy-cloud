load("@stand", "job", "link", "role", "service")
load("@test", "failure", "file", "input", "measure", "minutes", "step", "test")
load("@ui", "grid", "pages", "section", "stat", "table")

CATALOG_IMAGE = "apache/iceberg-rest-fixture@sha256:009f9f6897cc1e8fd6e8133c401c7a3e7c333c71293a621d06a71570ae989c29"
WAREHOUSE = "s3://warehouse/"
# These credentials have access only to the disposable fixture's bucket.
ACCESS_KEY = "stroppy"
SECRET_KEY = "stroppy-local-only"
REGION = "us-east-1"
AWS_ENV = {"AWS_ACCESS_KEY_ID": ACCESS_KEY, "AWS_SECRET_ACCESS_KEY": SECRET_KEY, "AWS_REGION": REGION}
OUT = "/out"

image = input.string("image", min_len = 1)
scale_factor = input.float("scale_factor", min = 0.01, max = 0.1, default = 0.01)
streams = input.int("streams", min = 1, max = 4, default = 2)
rows = input.int("rows", min = 1, max = 100000, default = 10000)

load_data = step("load_data", expected = minutes(5))
query = step("query", expected = minutes(10))
load_and_verify = step("load_and_verify", expected = minutes(2))
loaded_rows = measure("loaded_rows", unit = "none", better = "higher")
verified_rows = measure("verified_rows", unit = "none", better = "higher")
query_p95 = measure("query_p95", unit = "ms", better = "lower", by = ["query"])
phase_seconds = measure("phase_seconds", unit = "s", better = "lower", by = ["phase"])
phase_rate = measure("phase_rate", unit = "reqps", better = "higher", by = ["phase"])
load_report = file("load_report")
query_report = file("query_report")
workload_failed = failure("workload_failed")
report_missing = failure("report_missing", params = ["file"])
report_incomplete = failure("report_incomplete", params = ["file"])


def _s3(ip):
    return "http://%s:9000" % ip


def _catalog(ip):
    return "http://%s:8181" % ip


def _catalog_env(ip):
    return dict(AWS_ENV, CATALOG_WAREHOUSE = WAREHOUSE,
                CATALOG_IO__IMPL = "org.apache.iceberg.aws.s3.S3FileIO",
                CATALOG_S3_ENDPOINT = _s3(ip), CATALOG_S3_PATH__STYLE__ACCESS = "true")


def _trino_files(ip):
    return {"/etc/trino/catalog/iceberg.properties": "\n".join([
        "connector.name=iceberg",
        "iceberg.catalog.type=rest",
        "iceberg.rest-catalog.uri=" + _catalog(ip),
        "iceberg.rest-catalog.warehouse=" + WAREHOUSE,
        "fs.native-s3.enabled=true",
        "s3.endpoint=" + _s3(ip),
        "s3.region=" + REGION,
        "s3.path-style-access=true",
        "",
    ])}


def _stand(with_trino):
    iceberg = role("iceberg", size = "l" if with_trino else "s", mem = "standard")
    runner = role("runner", size = "m", mem = "standard", generator = True)
    # Bounded fixture data lives in the container, not in an unowned host bind.
    warehouse = service("warehouse", on = iceberg, image = "rustfs/rustfs:1.0.0", ports = [9000],
                        env = {"RUSTFS_ACCESS_KEY": ACCESS_KEY, "RUSTFS_SECRET_KEY": SECRET_KEY,
                               "RUSTFS_CONSOLE_ENABLE": "false", "RUSTFS_OBS_LOG_STDOUT_ENABLED": "true"},
                        ready = ["curl", "--fail", "http://127.0.0.1:9000/health/ready"],
                        security_opt = ["no-new-privileges"])
    create_bucket = job("create_bucket", on = iceberg, after = [warehouse], image = "curlimages/curl:8.23.0",
                 cmd = ["--silent", "--show-error", "--fail", "--max-time", "30", "--aws-sigv4",
                        "aws:amz:" + REGION + ":s3", "--user", ACCESS_KEY + ":" + SECRET_KEY,
                        "-X", "PUT", _s3("127.0.0.1") + "/warehouse"],
                 security_opt = ["no-new-privileges"])
    catalog = service("catalog", on = iceberg, after = [create_bucket], image = CATALOG_IMAGE, ports = [8181],
                      env = lambda m: _catalog_env(m.ip),
                      ready = ["curl", "--fail", "http://127.0.0.1:8181/v1/config"],
                      security_opt = ["no-new-privileges"])
    # Returned as written: the publication checks read the list.
    if with_trino:
        trino = service("trino", on = iceberg, after = [catalog], image = "trinodb/trino:476", ports = [8080],
                        files = lambda m: _trino_files(m.ip), env = AWS_ENV,
                        ready = ["/usr/lib/trino/bin/health-check"], security_opt = ["no-new-privileges"])
        return [iceberg, runner, warehouse, create_bucket, catalog, trino,
                link(runner, warehouse), link(runner, catalog), link(runner, trino)]
    return [iceberg, runner, warehouse, create_bucket, catalog, link(runner, warehouse), link(runner, catalog)]


def _store_args(st):
    return ["--catalog-uri", _catalog(st.catalog.first().ip), "--warehouse", WAREHOUSE,
            "--s3-endpoint", _s3(st.warehouse.first().ip)]


def _run(ctx, i, st, args, output = None):
    result = ctx.container(st.runner.first(), i.image, args = args, env = AWS_ENV, out = output)
    if not result.ok:
        ctx.fail(workload_failed, cause = result)
    return result


def _report(ctx, i, st, args, filename):
    result = _run(ctx, i, st, args + ["--report-file", OUT + "/" + filename], output = OUT)
    report = ctx.file.read(st.runner.first(), result.out + "/" + filename)
    if not report.ok:
        ctx.fail(report_missing, file = filename)
    return json.decode(report.text)


def _contribution(report, kind):
    for contribution in report.get("workload_reports", []):
        if contribution["kind"] == kind and contribution["schema"] == 1 and contribution["status"] == "ok":
            return contribution["data"]
    return None


def query_data(report):
    data = _contribution(report, "tpcds.query_benchmark")
    if data == None or data["engine"] != "trino" or not data["queries"]:
        return None
    phases = data["phases"]
    if sorted([p["name"] for p in phases if p["complete"]]) != ["power", "throughput"]:
        return None
    return data


def _run_tpcds(ctx, i, st):
    ctx.step(load_data)
    report = _report(ctx, i, st, ["run", "tpcds/s3", "--scale-factor", str(i.scale_factor)] + _store_args(st), "load.json")
    data = _contribution(report, "tpcds.s3_load")
    if data == None or len(data["tables"]) != 24 or data["total_rows"] <= 0:
        ctx.fail(report_incomplete, file = "load.json")
    ctx.save(load_report, data)
    ctx.record({loaded_rows: data["total_rows"]})

    ctx.step(query)
    url = "http://trino@%s:8080?catalog=iceberg&schema=tpcds" % st.trino.first().ip
    report = _report(ctx, i, st, ["run", "tpcds", "-d", "trino", "-D", "url=" + url,
                                 "--scale-factor", str(i.scale_factor), "--query-benchmark=true",
                                 "--streams", str(i.streams), "--steps", "query_power,query_throughput"], "query.json")
    data = query_data(report)
    if data == None:
        ctx.fail(report_incomplete, file = "query.json")
    ctx.save(query_report, data)
    for q in data["queries"]:
        ctx.record({query_p95: q["p95_ms"]}, query = q["name"])
    for p in data["phases"]:
        ctx.record({phase_seconds: p["seconds"], phase_rate: p["statements_per_second"]}, phase = p["name"])


def _run_simple(ctx, i, st):
    ctx.step(load_and_verify)
    _run(ctx, i, st, ["run", "simple-s3", "--rows", str(i.rows), "--no-save-report"] + _store_args(st))
    ctx.record({verified_rows: i.rows})


tpcds = test(
    "tpcds",
    inputs = [image, scale_factor, streams],
    stand = lambda i, env: _stand(True),
    steps = [load_data, query],
    measures = [loaded_rows, query_p95, phase_seconds, phase_rate],
    files = [load_report, query_report],
    failures = [workload_failed, report_missing, report_incomplete],
    run = _run_tpcds,
    pages = pages(results = section("query_results",
        grid(stat(loaded_rows.value()), stat(phase_rate.value(phase = "throughput"))),
        table(query_report.at("$.phases[*]"), columns = ["name", "seconds", "statements_per_second"]),
        table(query_report.at("$.queries[*]"), columns = ["name", "median_ms", "p95_ms", "max_ms"]))),
)

simple_s3 = test(
    "simple_s3",
    inputs = [image, rows],
    stand = lambda i, env: _stand(False),
    steps = [load_and_verify],
    measures = [verified_rows],
    failures = [workload_failed],
    run = _run_simple,
)
