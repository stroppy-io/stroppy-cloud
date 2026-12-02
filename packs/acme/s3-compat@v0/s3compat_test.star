load("@testing", "t")
load("s3compat.star", "s3compat", "report_missing", "s3tests_conf", "create_users")

IMAGES = {"image": "minio/minio:RELEASE.2026-01-01T00-00-00Z", "mc_image": "minio/mc:RELEASE.2026-01-01T00-00-00Z"}

def test_stand():
    st = t.stand(s3compat, inputs = IMAGES)
    t.eq(st.s3.count, 1)
    t.eq(st.users.count, 1)          # the users job runs on the server's node
    t.golden(st, "testdata/stand.json")

def test_report_missing_fails():
    ctx = t.fake_ctx(inputs = IMAGES)
    t.failed(s3compat, ctx, report_missing)

def test_conf_names_every_user():
    conf = s3tests_conf("10.0.0.1")
    for name in ("main", "alt", "tenant"):
        t.eq(conf.count("[s3 %s]" % name), 1)
    t.eq(conf.count("[iam]"), 1)
    t.eq(conf.count("access_key = main0access"), 1)

def test_users_command():
    cmd = create_users("10.0.0.1")
    t.eq(cmd.count("mc admin user add t"), 4)
    t.eq(cmd.startswith("mc alias set t http://10.0.0.1:9000"), True)
