load("@stand", "role")
load("@test", "measure", "seconds", "step", "test")
load("@testing", "t")
load("stroppy/s3@v0/s3.star", "s3")
load("stroppy/std@v0/haproxy.star", "tcp_config")
load("minio.star", "minio", "server_cmd")

_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")

def _stand(i, env):
    runner = role("runner", generator = True)
    return [runner] + s3.stand(minio, i, [runner]).items

def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)

_fixture = test("fixture", inputs = minio.inputs, stand = _stand, steps = [_step], measures = [_measure], run = _run)

# The launch sizes the drives; each takes at least one 93 GB step.
def test_four_nodes_with_four_nonreplicated_drives():
    disks = {"d%d" % n: 186 for n in range(1, 5)}
    st = t.stand(_fixture, machines = {"storage": {"vcpu": 16, "ram_gb": 64, "disks": disks}})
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

def test_the_balancer_check_is_an_http_1_1_request_minio_accepts():
    # MinIO answers 400 to HTTP/1.0 without Host: every node looked down.
    peer = struct(machine = struct(name = "storage-1"), ip = "10.0.0.5")
    cfg = tcp_config(9000, 9000, [peer], "/minio/health/live", 9000)
    t.eq("http-check send meth GET uri /minio/health/live ver HTTP/1.1 hdr Host localhost" in cfg, True)
