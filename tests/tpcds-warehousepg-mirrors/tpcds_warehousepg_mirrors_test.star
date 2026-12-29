load("@testing", "t")
load("test.star", "tpcds_warehousepg_mirrors")

REPORT = json.encode({"metrics": {}, "workload_reports": [{"kind": "tpcds.benchmark", "status": "ok", "data": {
    "t_pt": 0.4, "t_tt": 0.2, "t_dm": 0.01, "sequence_valid": True, "qphds_at_sf": 4243, "phases": [
        {"name": name, "status": "completed", "seconds": seconds}
        for name, seconds in [("power", 360.0), ("throughput_1", 340.0), ("maintenance_1", 16.0), ("throughput_2", 380.0), ("maintenance_2", 20.0)]]}}]})

def test_the_stand():
    st = t.stand(tpcds_warehousepg_mirrors, inputs = {})
    t.eq([st.mpp.count, st.mpp_segments.count, st.mpp_standby.count], [1, 2, 1])

def test_the_load_goes_to_the_coordinator():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcds_warehousepg_mirrors, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["--benchmark=true" in call["args"], ":5432/" in str(call)], [True, True])

def test_the_memory_of_a_host_is_shared_by_all_it_may_run():
    large = {"vcpu": 32, "ram_gb": 128, "disks": {"data": 2604}}
    st = t.stand(tpcds_warehousepg_mirrors, machines = {"head": large, "segments": large})
    files = st.mpp.files(st.head.first())
    config, gucs = files["/etc/stroppy/gpinitsystem_config"], files["/etc/stroppy/mpp-gucs-segments.conf"]
    t.eq([config.count("/data/mpp/primary"), config.count("/data/mpp/mirror")], [16, 16])
    limit = int(gucs.partition("gp_vmem_protect_limit = ")[2].partition("\n")[0])
    t.eq(100 * 1024  < limit * 32 and limit * 32 < 128 * 1024, True)
