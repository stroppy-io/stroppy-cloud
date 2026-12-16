load("@stand", "role")
load("@test", "measure", "seconds", "step", "test")
load("@testing", "t")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "s3")
load("garage.star", "bootstrap_cmd", "config", "garage")

_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")

def _stand(i, env):
    runner = role("runner", size = "xs", generator = True)
    return [runner] + s3.stand(garage, i, [runner]).items

def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)

_fixture = test("fixture", inputs = garage.inputs, stand = _stand, steps = [_step], measures = [_measure], run = _run)

def test_three_copies_on_four_data_disks():
    toml = config("10.0.0.5", 93)
    t.eq("replication_factor = 3" in toml, True)
    t.eq('rpc_public_addr = "10.0.0.5:3901"' in toml, True)
    for n in range(1, 5):
        t.eq('{ path = "/data%d", capacity = "93G" }' % n in toml, True)

def test_the_key_has_garage_form():
    t.eq(ACCESS_KEY.startswith("GK"), True)
    t.eq(len(ACCESS_KEY), 26)

def test_the_bootstrap_forms_the_cluster_before_the_bucket():
    st = t.stand(_fixture, inputs = {"storage_disk_gb": 93})
    t.eq(st.garage.count, 4)
    t.eq(st.garage_bootstrap.count, 1)
    t.eq(st.create_bucket.count, 1)
    cmd = bootstrap_cmd(["10.0.0.5", "10.0.0.6"], 372000000000)
    t.eq(cmd[-2:], ["10.0.0.5", "10.0.0.6"])
    t.eq(cmd[7], "372000000000")
