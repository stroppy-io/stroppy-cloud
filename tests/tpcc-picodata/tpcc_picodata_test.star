load("@testing", "t")
load("test.star", "tpcc_picodata")

def test_every_copy_brings_three_machines():
    for copies in [1, 2, 3]:
        st = t.stand(tpcc_picodata, inputs = {"copies": copies})
        t.eq([len(st.db.all()), st.picodata.count], [3 * copies, 3 * copies])

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_picodata, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("picodata" in first["args"], True)
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)

def test_a_big_machine_works_on_every_core():
    big = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": 1302}}}
    st = t.stand(tpcc_picodata, inputs = {}, machines = big)
    conf = json.decode(getattr(st, "picodata_16").files(st.db.first())["/etc/stroppy/picodata.yaml"])
    t.eq(conf["instance"]["memtx"]["memory"], "5888M")
    t.eq(conf["instance"]["failure_domain"]["host"], st.db.first().name)
