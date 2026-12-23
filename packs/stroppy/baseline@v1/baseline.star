# A short transaction over one table, over stroppy.
load("@test", "input")
load("stroppy/stroppy@v1", "at_rate")

fields = struct(
    rows = input.int("rows", min = 1, max = 1000000000, default = 250000, facet = "scale"),
)

def baseline(ctx, on, url, client, rows, vus, duration, step):
    """One short read and write transaction over a table of `rows`."""
    return at_rate(ctx, on, "baseline", ["--rows", str(rows), "--load-workers", "8"], url, client, vus, duration, step)
