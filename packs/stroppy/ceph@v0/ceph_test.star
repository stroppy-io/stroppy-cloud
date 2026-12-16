load("@stand", "role")
load("@test", "measure", "seconds", "step", "test")
load("@testing", "t")
load("stroppy/s3@v0/s3.star", "s3")
load("ceph.star", "ceph", "node_env")

_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")
_ips = ["10.0.0.5", "10.0.0.6", "10.0.0.7", "10.0.0.8"]

def _stand(i, env):
    runner = role("runner", size = "xs", generator = True)
    return [runner] + s3.stand(ceph, i, [runner]).items

def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)

_fixture = test("fixture", inputs = ceph.inputs, stand = _stand, steps = [_step], measures = [_measure], run = _run)

def test_three_monitors_and_a_node_number_each():
    env = node_env("10.0.0.8", _ips, 93)
    t.eq(env["MON_IPS"], "10.0.0.5,10.0.0.6,10.0.0.7")
    t.eq(env["NODE"], "3")
    t.eq(env["NODES"], "4")
    t.eq(env["DISKS"], "4")

def test_the_bluestore_file_fits_its_disk():
    t.eq(node_env("10.0.0.5", _ips, 93)["BLOCK_GB"], "88")

def test_a_gateway_on_every_node():
    st = t.stand(_fixture, inputs = {})
    t.eq(st.ceph.count, 4)
    t.eq(st.create_bucket.count, 1)
