load("@testing", "t")
load("tpcc.star", "tpcc", "tpcc_picodata", "disk_too_small", "consistency_failed")
load("stroppy/std@v0/workload.star", "delivery", report_file = "report")
load("stroppy/picodata@v0/picodata.star", "memtx_too_small", "tier_needs_machines")

def test_stand_three_nodes():
    st = t.stand(tpcc, inputs = {"replicas": 2})
    t.eq(st.db.count, 1)
    t.eq(st.db_replica.count, 2)
    t.golden(st, "testdata/stand-3.json")

def test_refuses_small_disk():
    st = t.bind(tpcc, inputs = {"warehouses": 10000}, db = t.machine(disk_gb = {"data": 100}))
    t.refused(tpcc, st, disk_too_small)

# A disk the launch sizes below what the workload takes is the platform's
# own refusal, on the input that sized it — before anything is created.
def test_refuses_a_disk_below_what_the_load_takes():
    st = t.stand(tpcc, inputs = {"warehouses": 1000, "db_disk_gb": 10})
    t.refused(tpcc, st, "disk_below_need")

def test_fails_on_consistency():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": "testdata/report-inconsistent.json"})
    t.failed(tpcc, ctx, consistency_failed)

# The script's own fields reach stroppy as its flags; a strict run records
# its deferred deliveries in the output directory and keeps them as a file.
def test_strict_terminal_model():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report, "/ws/out/tpcc-delivery.jsonl": "{}\n"}, inputs = {
        "warehouses": 2, "replicas": 0, "terminal_model": "strict", "tx_isolation": "serializable",
        "warehouse_start": 3, "pacing": True,
        "runs": [{"name": "main", "vus": 8, "executor": "constant-vus", "duration": seconds(30)}],
    })
    t.run(tpcc, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    for flag in ["--terminal-model=strict", "--tx-isolation=serializable", "--warehouse-start=3", "--pacing=true",
                 "--delivery-results=/out/tpcc-delivery.jsonl", "--scale-factor=2"]:
        t.eq(flag in args, True)
    t.eq([str(c["file"]) for c in t.calls(ctx, "save")], [str(report_file), str(delivery)])

# The stress model writes no deliveries: no flag, no file.
def test_stress_passes_no_delivery_file():
    report = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "tpcc/tx", "status": "completed",
                          "measurement_seconds": 30, "metrics": {}, "errors": {}})
    ctx = t.fake_ctx(files = {"/ws/out/report.json": report}, inputs = {"warehouses": 1, "replicas": 0})
    t.run(tpcc, ctx)
    args = t.calls(ctx, "container")[0]["args"]
    t.eq([a for a in args if a.startswith("--delivery-results")], [])

# A workload's data must fit the memory engine of tier default. Under auto
# tuning the engine is the arena a machine's RAM holds, not the size the
# form shows: a hundred warehouses stand on a machine whose RAM holds
# them, and the instances and the arena follow the machine's class.
def test_picodata_data_fits_the_memory_engine():
    st = t.stand(tpcc_picodata, inputs = {"warehouses": 100, "db_size": "l", "instances_per_machine": 0})
    t.eq(st.db.size, "l")
    # With no number given, an instance per vCPU of the machine, each a
    # service of its own.
    t.eq(getattr(st, "picodata_2").count, 1)

# Picodata keeps a workload's data in the arenas of tier default only: a
# thousand warehouses of TPC-C (100 GB) fit twenty arenas and not one,
# whatever other tiers the launch adds beside it.
def test_picodata_data_fits_tier_default():
    beside = [{"name": "default", "instances": 1}, {"name": "other", "instances": 30}]
    t.refused(tpcc_picodata, t.bind(tpcc_picodata, inputs = {"warehouses": 1000, "tiers": beside}), memtx_too_small)
    st = t.stand(tpcc_picodata, inputs = {"warehouses": 1000, "tiers": [{"name": "default", "instances": 20}]})
    t.eq(getattr(st, "picodata_20").count, 1)   # twenty instances stand

# A tier's replica sets need as many machines as the replication factor:
# refused before anything is bound, in words.
def test_picodata_tier_needs_its_machines():
    tiers = [{"name": "default", "instances": 2, "replication_factor": 2}]
    t.refused(tpcc_picodata, t.bind(tpcc_picodata, inputs = {"warehouses": 1, "instances_per_machine": 2, "tiers": tiers}),
              tier_needs_machines)
    st = t.stand(tpcc_picodata, inputs = {"warehouses": 1, "instances_per_machine": 1, "tiers": tiers})
    t.eq(st.db.count, 2)
