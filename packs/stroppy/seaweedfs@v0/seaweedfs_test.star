load("@stand", "role")
load("@test", "measure", "seconds", "step", "test")
load("@testing", "t")
load("stroppy/s3@v0/s3.star", "s3")
load("seaweedfs.star", "seaweedfs", "server_cmd")

_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")
_ips = ["10.0.0.5", "10.0.0.6", "10.0.0.7", "10.0.0.8"]

def _stand(i, env):
    runner = role("runner", size = "xs", generator = True)
    return [runner] + s3.stand(seaweedfs, i, [runner]).items

def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)

_fixture = test("fixture", inputs = seaweedfs.inputs, stand = _stand, steps = [_step], measures = [_measure], run = _run)

def test_three_masters_of_four_nodes():
    t.eq("-master=true" in server_cmd("10.0.0.5", _ips), True)
    t.eq("-master=false" in server_cmd("10.0.0.8", _ips), True)
    t.eq("-master.peers=10.0.0.5:9333,10.0.0.6:9333,10.0.0.7:9333" in server_cmd("10.0.0.8", _ips), True)

def test_a_second_copy_on_another_node():
    cmd = server_cmd("10.0.0.6", _ips)
    t.eq("-master.defaultReplication=001" in cmd, True)
    t.eq("-dir=/data/1,/data/2,/data/3,/data/4" in cmd, True)

def test_every_node_serves_s3():
    st = t.stand(_fixture, inputs = {})
    t.eq(st.seaweedfs.count, 4)
    t.eq(st.create_bucket.count, 1)
