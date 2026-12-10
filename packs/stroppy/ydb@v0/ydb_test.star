load("@stand", "link", "role")
load("@testing", "t")
load("ydb.star", "ydb", "mirror_needs_yandex")

_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")


def _stand(i, env):
    items = ydb.stand(i, env, struct(data_gb = i.data_gb))
    runner = role("runner", size = "xs", generator = True)
    return items + [runner, link(runner, ydb.client(items, i))]


def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)


_fixture = test(
    "fixture",
    inputs = ydb.inputs + [input.int("data_gb", min = 0, default = 3)],
    stand = _stand,
    steps = [_step],
    measures = [_measure],
    run = _run,
    # The shared benchmark calls the engine's refusal check with the
    # workload's facts; the fixture has none to give.
    can_start = lambda i, st: ydb.can_start(i, st, None),
    refusals = ydb.refusals,
)


def test_storage_floor_and_compute_endpoint():
    st = t.stand(_fixture)
    t.eq(len(st.db.all()), 1)
    t.eq(st.db.first().disk("data").gb, 100.0)
    compute = st.db_compute.first()
    t.eq(compute.disk("data").gb, 20.0)
    t.eq(ydb.url(st, struct(database_path = "/Root/stroppy", haproxy = 0, grpcs = False)), "grpc://%s:2136/Root/stroppy" % compute.ip)


def test_block_4_2_spreads_redundancy_over_storage_only():
    st = t.stand(_fixture, inputs = {
        "fault_tolerance": "block-4-2",
        "storage_nodes": 8,
        "database_nodes": 2,
        "pdisks_per_node": 2,
        "data_gb": 1001,
    })
    t.eq(len(st.db.all()), 8)
    for m in st.db.all():
        t.eq(m.disk("data").gb, 188.0)
    t.eq(len(st.db_compute.all()), 2)
    for m in st.db_compute.all():
        t.eq(m.disk("data").gb, 20.0)


# mirror-3-dc spreads the storage over three physical zones of one Yandex
# Cloud region: anywhere else the launch is refused before anything is
# created, in words.
def test_mirror_3_dc_needs_yandex_cloud():
    mirrored = {"fault_tolerance": "mirror-3-dc", "storage_nodes": 9}
    t.refused(_fixture, t.bind(_fixture, inputs = mirrored, provider = "aws"), mirror_needs_yandex)
    st = t.bind(_fixture, inputs = mirrored, provider = "yandex")
    t.eq(st.db.count, 9)


# A database node is ready without its proxies: the proxies start after the
# nodes, so the node's readiness asks it alone for the database's endpoints.
def test_a_database_node_is_ready_without_its_proxies():
    st = t.stand(_fixture, inputs = {"database_nodes": 2, "grpcs": True, "haproxy": 2})
    t.eq(st.haproxy.count, 2)
    t.eq(ydb.ready("/Root/stroppy"),
         ["CMD-SHELL", 'test -n "$(/ydb -e grpc://127.0.0.1:2136 -d /Root/stroppy discovery list)"'])


# Without erasure the storage spreads over as many nodes as the launch
# gives, as the v0.7 stands did, and the state storage is kept on three of
# them from the third on; an erasure keeps its own quorum.
def test_the_state_storage_is_kept_on_three_nodes_without_erasure():
    for erasure, nodes, want in (("none", 1, 1), ("none", 2, 1), ("none", 3, 3), ("none", 8, 3), ("block-4-2", 8, 5), ("mirror-3-dc", 9, 9)):
        t.eq(ydb.state_replicas(erasure, nodes), want)
