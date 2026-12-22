# TPC-B and stroppy's own small loads. Each is one invocation: the rows and
# then the transactions, since the rows take seconds.
load("@source", "metric")
load("@test", "input", "measure")
load("stroppy.star", "stroppy", "target")
load("tpcc.star", "errors")

fields = struct(
    # TPC-B: a branch is a hundred thousand accounts, about 15 MB.
    branches = input.int("branches", min = 1, max = 100000, default = 10, facet = "scale"),
    accounts = input.int("accounts", min = 2, max = 100000000, default = 100000, facet = "scale"),
    rows = input.int("rows", min = 1, max = 1000000000, default = 250000, facet = "scale"),
    sql = input.text("sql", default = "SELECT 1"),
)
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(stroppy_tps)"))
qps = measure("qps", unit = "reqps", better = "higher", series = metric("sum(stroppy_queries_per_second)"))

def _run(ctx, on, script, args, url, client, vus, duration, step):
    return stroppy(ctx, on, script, target(client, url, vus) + args + ["--executor", "constant-vus", "--vus", str(vus), "--duration", str(duration)], step)

def tpcb(ctx, on, url, client, branches, vus, duration, step, procedures = False):
    """The teller's transaction. procedures: its logic in the database."""
    return _run(ctx, on, "tpcb/procs" if procedures else "tpcb/tx", ["--scale-factor", str(branches), "--load-workers", "8"], url, client, vus, duration, step)

def banking(ctx, on, url, client, accounts, vus, duration, step):
    """Transfers between accounts, then a check that no money was lost."""
    return _run(ctx, on, "banking", ["--accounts", str(accounts)], url, client, vus, duration, step)

def baseline(ctx, on, url, client, rows, vus, duration, step):
    """One short read and write transaction over a table of `rows`."""
    return _run(ctx, on, "baseline", ["--rows", str(rows), "--load-workers", "8"], url, client, vus, duration, step)

def simple(ctx, on, url, client, vus, duration, step):
    """Lookups and writes by key."""
    return _run(ctx, on, "simple", [], url, client, vus, duration, step)

def execute_sql(ctx, on, url, client, sql, vus, duration, step):
    """The given SQL, over and over. `--= name` starts a query of its own."""
    named = [line for line in sql.splitlines() if line.strip().startswith("--=")]
    return _run(ctx, on, "execute_sql", ["--sql-body", sql if named else "--= query\n" + sql], url, client, vus, duration, step)

def values(report):
    """What a run yields: ctx.record(values(report))."""
    out = {errors: report.data.get("errors", {}).get("terminal_errors", 0)}
    for name, m in [("tps", tps), ("queries_per_second", qps)]:
        found = report.data.get("metrics", {}).get(name)
        if found != None:
            out[m] = found["total"]
    return out
