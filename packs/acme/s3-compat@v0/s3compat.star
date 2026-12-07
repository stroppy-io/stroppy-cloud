# S3 server compatibility with ceph/s3-tests: the server under test, its
# users, the suite run. pytest through S3TEST_CONF with four users; subsets
# by -m markers. The report is JSON (pytest-json-report), so no XML parsing.
load("@test",   "test", "input", "step", "measure", "file", "failure", "rank", "minutes")
load("@stand",  "role", "disk", "service", "job", "link")
load("@source", "cel")
load("@ui",     "pages", "column", "fmt", "section", "grid", "stat", "table", "checks")

# Keys of the test users: the stand is single-use, there are no secrets here.
USERS = {
    "main":   ("main0access", "main0secret"),
    "alt":    ("alt00access", "alt00secret"),
    "tenant": ("tnt00access", "tnt00secret"),
    "iam":    ("iam00access", "iam00secret"),
}
ROOT = ("root0access", "root0secret")

# -- Inputs --
image    = input.string("image")                                     # the S3 server under test: minio/minio:<tag>
mc_image = input.string("mc_image")                                  # its admin CLI: minio/mc:<tag>
suite    = input.string("suite", default = "acme/s3-tests:2026.11")   # s3-tests + pytest-json-report
markers  = input.string("markers", default = "not fails_on_rgw and not webidentity_test and not test_of_sts")

# -- Step, measures, file --
s_suite   = step("suite", expected = minutes(20))
passed    = measure("passed", unit = "none", better = "higher")
failed    = measure("failed", unit = "none", better = "lower")
skipped   = measure("skipped", unit = "none", better = "lower")
errors    = measure("errors", unit = "none", better = "lower")
pass_rate = measure("pass_rate", unit = "percent", better = "higher")
report    = file("report", kind = "json")                             # the pytest-json-report file

suite_crashed  = failure("suite_crashed")                              # pytest died, the tests did not fail
report_missing = failure("report_missing", params = ["error"])

c_server = column("server")
c_result = column("result")

# -- The stand: the server under test, its users, the suite's machine --
def stand(i, env):
    node = role("s3", size = "m", mem = "standard",
                disks = [disk("data", gb = 100, mount = "/data")])
    runner = role("runner", size = "s", mem = "standard", generator = True)
    s3 = service("s3", on = node, image = i.image, ports = [9000], cmd = ["server", "/data"], mounts = {"/data": "data/minio"},
                 env = {"MINIO_ROOT_USER": ROOT[0], "MINIO_ROOT_PASSWORD": ROOT[1]},
                 ready = ["curl", "-sf", "http://localhost:9000/minio/health/ready"])
    users = job("users", on = node, image = i.mc_image, after = [s3],
                entrypoint = ["/bin/sh"], cmd = lambda m: ["-c", create_users(m.ip)])
    return [node, runner, s3, users, link(runner, s3)]

def create_users(ip):
    lines = ["mc alias set t http://%s:9000 %s %s" % (ip, ROOT[0], ROOT[1])]
    for name, (access, secret) in USERS.items():
        lines.append("mc admin user add t %s %s" % (access, secret))
        lines.append("mc admin policy attach t readwrite --user %s" % access)
    return " && ".join(lines)

def s3tests_conf(ip):
    sections = ["[DEFAULT]\nhost = %s\nport = 9000\nis_secure = False\n" % ip,
                "[fixtures]\nbucket prefix = s3t-{random}-\n"]
    for name, (access, secret) in USERS.items():
        head = "[iam]" if name == "iam" else "[s3 %s]" % name
        sections.append("%s\nuser_id = %s\ndisplay_name = %s\nemail = %s@example.com\naccess_key = %s\nsecret_key = %s\n"
                        % (head, name, name, name, access, secret))
    return "\n".join(sections)

# -- The body --
def run(ctx, i, st):
    ctx.step(s_suite)
    r = ctx.container(st.runner.first(), i.suite, out = "/out",
                      env = {"S3TEST_CONF": "/etc/s3tests.conf"},
                      files = {"/etc/s3tests.conf": s3tests_conf(st.s3.first().ip)},
                      args = ["pytest", "s3tests/functional", "-m", i.markers,
                              "--json-report", "--json-report-file=/out/report.json"])
    if r.exit_code not in (0, 1):                  # 1 = some tests failed: a result, not a crash
        ctx.fail(suite_crashed, cause = r)

    f = ctx.file.read(st.runner.first(), r.out + "/report.json")
    if not f.ok:
        ctx.fail(report_missing, error = f.error)
    data = json.decode(f.text)
    ctx.save(report, data)
    sm = data["summary"]
    total = sm.get("total", 0)
    ctx.record({
        passed:    sm.get("passed", 0),
        failed:    sm.get("failed", 0),
        skipped:   sm.get("skipped", 0),
        errors:    sm.get("error", 0),
        pass_rate: 100.0 * sm.get("passed", 0) / total if total else 0,
    })

s3compat = test("s3compat",
    inputs   = [image, mc_image, suite, markers],
    stand    = stand,
    steps    = [s_suite],
    measures = [passed, failed, skipped, errors, pass_rate],
    files    = [report],
    failures = [suite_crashed, report_missing],
    run      = run,
    pages    = pages(
        row = {
            c_server: fmt("server", image = image),
            c_result: grid(stat(pass_rate.value()), stat(failed.value())),
        },
        results = section("results",
            grid(stat(pass_rate.value()), stat(passed.value()), stat(failed.value()),
                 stat(skipped.value()), stat(errors.value())),
            checks(report.at("$.tests[*]"), ok = cel("outcome == 'passed'"), label = "nodeid"),
            table(report.at("$.tests[?(@.outcome != 'passed')]"), columns = ["nodeid", "outcome"])),
    ),
    ranks = [rank("pass_rate_best", pass_rate, aggregate = "latest", compare_by = [image, markers])],
)
