load("@testing", "t")
load("tpcc_picodata.star", "tpcc_picodata")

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
