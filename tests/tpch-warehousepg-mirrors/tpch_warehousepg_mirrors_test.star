load("@testing", "t")
load("test.star", "tpch_warehousepg_mirrors")

REPORT = json.encode({"workload_reports": [{"kind": "tpch.benchmark", "status": "ok", "data": {"qphh_at_size": 1500.5, "selected_run": 1, "runs": [
    {"number": 1, "power": {"complete": True, "measurement_seconds": 40}, "throughput": {"complete": True, "measurement_seconds": 70}}]}}]})

def test_the_stand():
    st = t.stand(tpch_warehousepg_mirrors, inputs = {})
    t.eq([st.mpp.count, st.mpp_segments.count, st.mpp_standby.count], [1, 2, 1])

def test_the_load_goes_to_the_coordinator():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"scale_factor": 10})
    t.run(tpch_warehousepg_mirrors, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq([call["args"][call["args"].index("--streams") + 1] == "3", ":5432/" in str(call)], [True, True])

def test_the_memory_of_a_host_is_shared_by_all_it_may_run():
    large = {"vcpu": 32, "ram_gb": 128, "disks": {"data": 2604}}
    st = t.stand(tpch_warehousepg_mirrors, machines = {"head": large, "segments": large})
    files = st.mpp.files(st.head.first())
    config, gucs = files["/etc/stroppy/gpinitsystem_config"], files["/etc/stroppy/mpp-gucs-segments.conf"]
    t.eq([config.count("/data/mpp/primary"), config.count("/data/mpp/mirror")], [16, 16])
    limit = int(gucs.partition("gp_vmem_protect_limit = ")[2].partition("\n")[0])
    t.eq(100 * 1024  < limit * 32 and limit * 32 < 128 * 1024, True)
