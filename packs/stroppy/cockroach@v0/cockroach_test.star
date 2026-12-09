load("@stand", "link", "role")
load("@testing", "t")
load("cockroach.star", "cockroach")

_workload = struct(data_gb = 1000, raw_data_gb = 500, longest_step_s = 1800)
_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")

def _stand(i, env):
    items = cockroach.stand(i, env, _workload)
    runner = role("runner", size = "xs", generator = True)
    return items + [runner, link(runner, cockroach.client(items, i))]

def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)

_fixture = test("fixture", inputs = cockroach.inputs, stand = _stand, steps = [_step], measures = [_measure], run = _run)

def test_single_node_client():
    st = t.stand(_fixture, inputs = {"nodes": 1})
    t.eq(len(st.db.all()), 1)
    db = st.db.first()
    t.eq(db.disk("data").gb, 1000.0)
    t.eq(cockroach.url(st, struct(haproxy = 0, secure = False)), "postgresql://root@%s:26257/defaultdb?sslmode=disable" % db.ip)

def test_five_nodes_share_replicated_data_and_use_proxy():
    st = t.stand(_fixture, inputs = {"nodes": 5, "haproxy": 2})
    t.eq(len(st.db.all()), 5)
    t.eq(len(st.proxy.all()), 2)
    for db in st.db.all():
        t.eq(db.disk("data").gb, 600.0)
    t.eq(cockroach.url(st, struct(haproxy = 2, secure = False)), "postgresql://root@%s:26257/defaultdb?sslmode=disable" % st.proxy.first().ip)
