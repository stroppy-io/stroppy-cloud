load("@stand", "role")
load("@test", "measure", "seconds", "step", "test")
load("@testing", "t")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "PORT", "SECRET_KEY", "s3")
load("s3r.star", "config", "init_sql", "node_env", "s3r")

_step = step("run", expected = seconds(1))
_measure = measure("m", unit = "ms", better = "lower")

def _stand(i, env):
    runner = role("runner", size = "xs", generator = True)
    return [runner] + s3.stand(s3r, i, [runner]).items

def _run(ctx, i, st):
    ctx.sleep(seconds(0), step = _step)

_fixture = test("fixture", inputs = s3r.inputs, stand = _stand, steps = [_step], measures = [_measure], run = _run)

_ips = ["10.0.0.5", "10.0.0.6", "10.0.0.7", "10.0.0.8"]

def test_every_node_is_an_instance_of_one_replicaset():
    yml = config("10.0.0.6", _ips)
    t.eq("name: default_1_2" in yml, True)
    t.eq("replicaset_name: default_1" in yml, True)
    t.eq("replication_factor: 4" in yml, True)
    t.eq('peer: ["10.0.0.5:3001", "10.0.0.6:3001", "10.0.0.7:3001", "10.0.0.8:3001"]' in yml, True)
    t.eq("host: node2" in yml, True)
    t.eq('listen: "0.0.0.0:%d"' % PORT in yml, True)
    t.eq('advertise: "10.0.0.6:%d"' % PORT in yml, True)

def test_only_the_first_node_initializes_the_cluster():
    t.eq(node_env("10.0.0.5", _ips)["S3R_INIT_ENABLED"], "true")
    t.eq(node_env("10.0.0.5", _ips)["S3R_INIT_EXPECT_INSTANCES"], "4")
    t.eq(node_env("10.0.0.7", _ips)["S3R_INIT_ENABLED"], "false")

def test_objects_are_coded_two_plus_two_over_every_disk():
    sql = init_sql(93)
    t.eq("""SET s3r_storage.erasure = '[{"k":2,"m":2}]'""" in sql, True)
    for n in range(1, 5):
        t.eq('{"path":"/var/lib/picodata/s3r/d%d","failure_domain":"hba=d%d","capacity":"77GiB"}' % (n, n) in sql, True)
    t.eq("extent_size = '1GiB'" in sql, True)
    t.eq('"access_key":"%s","secret_key":"%s"' % (ACCESS_KEY, SECRET_KEY) in sql, True)

def test_the_bucket_waits_for_the_cluster():
    st = t.stand(_fixture, inputs = {"storage_disk_gb": 93})
    t.eq(st.s3r.count, 4)
    t.eq(st.create_bucket.count, 1)
