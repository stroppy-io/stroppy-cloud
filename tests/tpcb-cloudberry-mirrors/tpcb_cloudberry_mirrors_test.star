load("@testing", "t")
load("test.star", "tpcb_cloudberry_mirrors")

REPORT = json.encode({"errors": {"terminal_errors": 0}, "metrics": {"tps": {"total": 700}, "queries_per_second": {"total": 2800}}, "workload_reports": []})

def test_the_stand():
    st = t.stand(tpcb_cloudberry_mirrors, inputs = {})
    t.eq([st.mpp.count, st.mpp_segments.count, st.mpp_standby.count], [1, 2, 1])

def test_the_load_goes_to_the_coordinator():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {"procedures": True})
    t.run(tpcb_cloudberry_mirrors, ctx)
    call = t.calls(ctx, "container")[-1]
    t.eq(["tpcb/procs" in str(call), ":5432/" in str(call)], [True, True])

def test_the_memory_of_a_host_is_shared_by_all_it_may_run():
    large = {"vcpu": 32, "ram_gb": 128, "disks": {"data": 2604}}
    st = t.stand(tpcb_cloudberry_mirrors, machines = {"head": large, "segments": large})
    files = st.mpp.files(st.head.first())
    config, gucs = files["/etc/stroppy/gpinitsystem_config"], files["/etc/stroppy/mpp-gucs-segments.conf"]
    t.eq([config.count("/data/mpp/primary"), config.count("/data/mpp/mirror")], [4, 4])
    limit = int(gucs.partition("gp_vmem_protect_limit = ")[2].partition("\n")[0])
    t.eq(100 * 1024 / 2 < limit * 8 and limit * 8 < 128 * 1024, True)

def test_the_standby_is_made_by_its_own_command():
    st = t.stand(tpcb_cloudberry_mirrors, inputs = {})
    script = st.mpp.files(st.head.first())["/etc/stroppy/mpp-cluster.sh"]
    init = [line for line in script.splitlines() if line.startswith("gpinitsystem ")][0]
    t.eq(["STANDBY" in init, 'gpinitstandby -a -s "$STANDBY"' in script], [False, True])

def test_only_a_cluster_whose_forming_broke_off_is_formed_anew():
    st = t.stand(tpcb_cloudberry_mirrors, inputs = {})
    files = st.mpp.files(st.head.first())
    t.eq("if as_gpadmin test -f /data/mpp/.forming; then mode=again" in files["/etc/stroppy/mpp-init.sh"], True)
    before, after = files["/etc/stroppy/mpp-cluster.sh"].split('if [ "$1" = again ]; then')
    t.eq(['bash -c "$clear"' in before, 'bash -c "$clear"' in after, after.strip().endswith("rm /data/mpp/.forming")], [False, True, True])
