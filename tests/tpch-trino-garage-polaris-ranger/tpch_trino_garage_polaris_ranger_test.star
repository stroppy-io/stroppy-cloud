load("@testing", "t")
load("test.star", "tpch_trino_garage_polaris_ranger")

REPORT = json.encode({"metrics": {}, "errors": {"terminal_errors": 0}, "workload_reports": [
    {"kind": "tpch.s3_load", "status": "ok", "data": {"write_seconds": 12.5, "total_bytes": 4000}}]})

def test_the_stand():
    st = t.stand(tpch_trino_garage_polaris_ranger, inputs = {})
    t.eq([len(r.all()) for r in [st.storage, st.meta, st.head, st.engine, st.runner]], [6, 3, 1, 3, 1])
    t.eq([st.garage.count, st.trino.count, st.trino_worker.count, st.s3_engine.count], [6, 1, 3, 3])
    # Any one machine of the catalog may be lost.
    t.eq([st.catalog.count, st.postgres.count, st.etcd.count], [3, 3, 3])
    # Garage refuses an upload with the checksum an AWS SDK adds by default.
    t.eq(st.catalog.env(st.meta.first())["AWS_REQUEST_CHECKSUM_CALCULATION"], "WHEN_REQUIRED")

def test_the_catalog_waits_for_the_rights_of_its_user():
    st = t.stand(tpch_trino_garage_polaris_ranger, inputs = {})
    script = st.ranger.files["/home/ranger/scripts/create-ranger-services.py"]
    t.eq(['"stroppy_polaris", "polaris", "root"' in script.replace('","', '", "'), "create_policy" in script], [True, True])
    t.eq(st.ranger.ready[-1].endswith("/service/stroppy_polaris/policy/everything"), True)

def test_the_head_plans_and_the_workers_work():
    large = {"vcpu": 32, "ram_gb": 256}
    st = t.stand(tpch_trino_garage_polaris_ranger, machines = {"engine": large})
    config, worker = st.trino.files(st.head.first())["/etc/trino/config.properties"], st.trino_worker.files(st.engine.first())
    t.eq(["coordinator=true" in config, "include-coordinator=false" in config], [True, True])
    t.eq(["coordinator=false" in worker["/etc/trino/config.properties"], "-Xmx204G" in worker["/etc/trino/jvm.config"]], [True, True])

def test_loads_then_gathers_statistics_then_asks():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"mode": "pass"})
    t.run(tpch_trino_garage_polaris_ranger, ctx)
    calls = [str(call["args"]) for call in t.calls(ctx, "container")]
    t.eq(["s3://warehouse" in calls[0], "--catalog-credential" in calls[0]], [True, True])
    t.eq(["ANALYZE lineitem" in calls[-2], "--query-timeout" in calls[-1], ":8080?" in calls[-1]], [True, True, True])

def test_the_whole_run_starts_from_the_report_of_the_load():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpch_trino_garage_polaris_ranger, ctx)
    work = t.calls(ctx, "container")[-1]
    args = work["args"]
    t.eq([args[args.index("--mode") + 1], args[args.index("--load-report") + 1], "--catalog-uri" in args], ["full", "/stroppy/load.json", True])
    t.eq([work["files"]["/stroppy/load.json"], ":8080?" in str(work)], [REPORT, True])

def test_the_catalog_tells_its_clients_to_bring_their_own_keys():
    made = json.decode(t.stand(tpch_trino_garage_polaris_ranger, inputs = {}).catalog_warehouse.env["CATALOG"])["catalog"]
    t.eq(made["properties"]["header.X-Iceberg-Access-Delegation"], "none")
