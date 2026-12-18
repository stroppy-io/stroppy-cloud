# stroppy itself as a workload: the image of a release, its command line,
# the metrics of its progress and activities.
load("@test", "progress")
load("@source", "metric")

# Step names of stroppy, declared once.
LOAD_DATA = "load_data"
WARMUP = "warmup"
RUN = "workload"

# Tags pushed and verified by the release's docker-registry workflow.
_builds = {"6.5.0": "v6.5.0.76", "6.6.0": "v6.6.0.77", "6.7.0": "v6.7.0.78", "6.7.1": "v6.7.1.79"}
OUT = "/out"
REPORT = "/report.json"

# latency_quantiles are the ranks a latency series carries, each under its
# own `quantile` label: a measure over them is by = ["tx", "quantile"].
latency_quantiles = ["0.5", "0.9", "0.95", "0.99"]

def latency_quantile(q):
    """One latency rank per transaction over the last 30 s, in ms, under its own quantile label."""
    return 'label_set(label_move(histogram_quantile(%s, sum by (le, tx_name) (rate(stroppy_tx_total_duration_bucket[30s]))), "tx_name", "tx"), "quantile", "%s")' % (q, q)

def release(v):
    """What a stroppy release is: image, arguments, progress, report."""
    return struct(
        version = v,
        image = "ghcr.io/stroppy-io/stroppy:" + _builds[v],
        args = args,
        progress = progress(
            ratio = metric("max(stroppy_progress_ratio)"),
            activities = metric("stroppy_progress_current and stroppy_progress_activity_active > 0"),
        ),
        step_started = lambda step: metric('max(stroppy_progress_events_total{event="started",step="%s"})' % step),
        latency_quantiles = latency_quantiles,
        latency_ms = " OR ".join([latency_quantile(q) for q in latency_quantiles]),
        report_schema = {
            "type": "object",
            "required": ["schema", "kind", "id", "workload", "status", "measurement_seconds", "metrics", "errors"],
            "properties": {
                "schema": {"type": "integer", "const": 4},
                "kind": {"type": "string", "const": "run"},
                "id": {"type": "string"},
                "workload": {"type": "string"},
                "status": {"type": "string"},
                "measurement_seconds": {"type": "number"},
                "metrics": {"type": "object"},
                "errors": {"type": "object"},
                "steps": {"type": "array"},
                "workload_reports": {"type": "array"},
            },
        },
    )

def args(script, driver, url, params, duration = None, vus = None):
    """The released v6 CLI, keeping SQL and parameters as separate argv values."""
    out = ["run", script, "-d", driver, "-D", "url=" + url,
           "--log-mode", "production", "--no-save-report", "--report-file", OUT + REPORT]
    if duration != None:
        out += ["--executor=constant-vus", "--duration=" + str(duration)]
    if vus != None:
        out.append("--vus=" + str(vus))
    for key, value in params.items():
        if value != None:
            out.append("--%s=%s" % (key, value))
    return out

stroppy = struct(
    release = release,
    LOAD_DATA = LOAD_DATA,
    WARMUP = WARMUP,
    RUN = RUN,
)
