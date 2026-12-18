load("@testing", "t")
load("ydb_managed.star", "simple_dedicated", "tpcb_dedicated")

REPORT = json.encode({"schema": 4, "kind": "run", "id": "x", "workload": "%s", "status": "completed",
                      "measurement_seconds": 30, "metrics": {}, "errors": {}})

# The load before the measurement is a step of its own: TPC-B and simple on
# a managed YDB measure from stroppy's workload step, as on every engine.
def test_the_measurement_starts_after_the_load():
    for test, script in [(tpcb_dedicated, "tpcb/tx"), (simple_dedicated, "simple")]:
        ctx = t.fake_ctx(files = {"/ws/out/report.json": REPORT % script})
        t.eq([w["step"] for w in t.run(test, ctx)], ["load", "measure"])
