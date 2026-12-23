# Transfers between accounts over stroppy.
load("@test", "input")
load("stroppy/stroppy@v1", "at_rate")

fields = struct(
    accounts = input.int("accounts", min = 2, max = 100000000, default = 100000, facet = "scale"),
)

def banking(ctx, on, url, client, accounts, vus, duration, step):
    """Transfers between accounts, then a check that no money was lost."""
    return at_rate(ctx, on, "banking", ["--accounts", str(accounts)], url, client, vus, duration, step)
