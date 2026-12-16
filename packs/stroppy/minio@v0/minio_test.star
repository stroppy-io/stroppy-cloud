load("@stand", "role")
load("@test", "measure", "seconds", "step", "test")
load("@testing", "t")
load("stroppy/s3@v0/s3.star", "s3")
load("minio.star", "minio", "server_cmd")

_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")

def _stand(i, env):
    runner = role("runner", size = "xs", generator = True)
    return [runner] + s3.stand(minio, i, [runner]).items

def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)

_fixture = test("fixture", inputs = minio.inputs, stand = _stand, steps = [_step], measures = [_measure], run = _run)

def test_four_nodes_with_four_nonreplicated_drives():
    st = t.stand(_fixture, inputs = {"storage_disk_gb": 186})
    t.eq(len(st.storage.all()), 4)
    for node in st.storage.all():
        for n in range(1, 5):
            t.eq(node.disk("d%d" % n).gb, 186.0)

def test_every_node_lists_sixteen_drives():
    cmd = server_cmd(["10.0.0.9", "10.0.0.3", "10.0.0.7", "10.0.0.5"])
    endpoints = [a for a in cmd if a.startswith("http://")]
    t.eq(len(endpoints), 16)
    t.eq(endpoints[0], "http://10.0.0.9:9000/data1")
    t.eq(endpoints[15], "http://10.0.0.5:9000/data4")

def test_the_runner_calls_its_own_balancer():
    st = t.stand(_fixture, inputs = {})
    t.eq(st.s3_runner.count, 1)
    t.eq(st.create_bucket.count, 1)
