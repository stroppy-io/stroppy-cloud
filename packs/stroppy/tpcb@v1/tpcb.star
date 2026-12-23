# TPC-B over stroppy. One invocation: the rows and then the transactions,
# since the rows take seconds.
load("@test", "input")
load("stroppy/stroppy@v1", "at_rate")

fields = struct(
    # TPC-B: a branch is a hundred thousand accounts, about 15 MB.
    branches = input.int("branches", min = 1, max = 100000, default = 10, facet = "scale"),
    # For a database that has them: tpcb(procedures = ...) takes the answer.
    procedures = input.bool("procedures", default = False, facet = "option"),
)

def gigabytes(branches):
    return branches * 0.015

def tpcb(ctx, on, url, client, branches, vus, duration, step, procedures = False):
    """The teller's transaction. procedures: its logic in the database."""
    return at_rate(ctx, on, "tpcb/procs" if procedures else "tpcb/tx", ["--scale-factor", str(branches), "--load-workers", "8"], url, client, vus, duration, step)
