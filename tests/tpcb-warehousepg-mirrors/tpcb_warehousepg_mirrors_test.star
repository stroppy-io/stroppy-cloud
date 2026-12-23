load("@testing", "t")
load("test.star", "tpcb_warehousepg_mirrors")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_warehousepg_mirrors, inputs = {})
    t.eq([st.mpp.count, st.mpp_segments.count, st.mpp_standby.count], [1, 2, 1])

def test_the_load_goes_to_the_coordinator():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_warehousepg_mirrors, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), ":5432/" in str(call)], [True, True])

def test_the_memory_of_a_host_is_shared_by_all_it_may_run():
    large = {"vcpu": 32, "ram_gb": 128, "disks": {"data": 2604}}
    st = t.stand(tpcb_warehousepg_mirrors, machines = {"head": large, "segments": large})
    files = st.mpp.files(st.head.first())
    config, gucs = files["/etc/stroppy/gpinitsystem_config"], files["/etc/stroppy/mpp-gucs-segments.conf"]
    t.eq([config.count("/data/mpp/primary"), config.count("/data/mpp/mirror")], [4, 4])
    limit = int(gucs.partition("gp_vmem_protect_limit = ")[2].partition("\n")[0])
    t.eq(100 * 1024 / 2 < limit * 8 and limit * 8 < 128 * 1024, True)
