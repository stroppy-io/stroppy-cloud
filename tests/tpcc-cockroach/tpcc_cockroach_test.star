load("@testing", "t")
load("test.star", "tpcc_cockroach")

def test_the_stand_follows_the_nodes():
    for nodes in ["1", "3", "5"]:
        st = t.stand(tpcc_cockroach, inputs = {"nodes": nodes})
        t.eq([len(st.db.all()), st.cockroach.count, st.haproxy.count], [int(nodes), int(nodes), 1])

REPORT = json.encode({"errors": {"terminal_errors": 0}, "workload_reports": [{"kind": "tpcc.compliance", "status": "ok", "data": {"tpm_c": 12397}}]})

def test_it_loads_and_measures():
    ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT}, inputs = {})
    t.run(tpcc_cockroach, ctx)
    first, second = t.calls(ctx, "container")
    t.eq("crdb" in first["args"], True)
    t.eq("--no-steps" in first["args"], True)
    t.eq("--duration" in second["args"], True)

def test_the_spill_fits_beside_the_store():
    for gb, wanted in {93: "9GiB", 1302: "32GiB"}.items():
        st = t.stand(tpcc_cockroach, machines = {"db": {"vcpu": 32, "ram_gb": 128, "disks": {"data": gb}}})
        t.eq("--max-disk-temp-storage=" + wanted in st.cockroach.cmd(st.db.first()), True)
