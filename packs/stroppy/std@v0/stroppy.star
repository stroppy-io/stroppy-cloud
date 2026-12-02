# stroppy itself as a workload: the image of a release, its command line,
# the metrics of its progress and activities.
load("@test", "progress")
load("@source", "metric")

# Step names of stroppy, declared once.
LOAD_DATA = "load_data"
WARMUP = "warmup"
RUN = "run"

def release(v):
    """What a stroppy release is: image, arguments, progress, report."""
    return struct(
        version = v,
        image = "ghcr.io/stroppy-io/stroppy:" + v,
        args = args,
        progress = lambda step: progress(
            ratio = metric('stroppy_progress_ratio{step = "%s"}' % step),
            activities = metric('stroppy_activity_done{step = "%s"}' % step),
        ),
        step_started = lambda step: metric('stroppy_step_started{step = "%s"}' % step),
        latency_ms = "histogram_quantile(0.99, sum by (le, tx) (rate(stroppy_latency_ms_bucket[30s])))",
        error_counts = lambda: metric("sum by (code) (rate(stroppy_errors_total[30s]))"),
        report_schema = {
            "type": "object",
            "required": ["tpmc", "efficiency", "checks"],
            "properties": {
                "tpmc": {"type": "number"},
                "efficiency": {"type": "number"},
                "checks": {"type": "array"},
            },
        },
    )

def args(url, script, steps, warehouses = None, warmup = None, duration = None):
    """The command line of one stroppy run."""
    out = ["run", url, script, "--steps", ",".join(steps)]
    if warehouses != None:
        out += ["--warehouses", str(warehouses)]
    if warmup != None:
        out += ["--warmup", str(warmup.seconds) + "s"]
    if duration != None:
        out += ["--duration", str(duration.seconds) + "s"]
    return out

stroppy = struct(
    release = release,
    LOAD_DATA = LOAD_DATA,
    WARMUP = WARMUP,
    RUN = RUN,
)
