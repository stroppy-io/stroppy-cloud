# stroppy's lookups and writes by key.
load("stroppy/stroppy@v1", "at_rate")

def simple(ctx, on, url, client, vus, duration, step):
    """Lookups and writes by key."""
    return at_rate(ctx, on, "simple", [], url, client, vus, duration, step)
