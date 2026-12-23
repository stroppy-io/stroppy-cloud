# SQL of the launch, over stroppy.
load("@test", "input")
load("stroppy/stroppy@v1", "at_rate")

fields = struct(
    sql = input.text("sql", default = "SELECT 1"),
)

def execute_sql(ctx, on, url, client, sql, vus, duration, step):
    """The given SQL, over and over. `--= name` starts a query of its own."""
    named = [line for line in sql.splitlines() if line.strip().startswith("--=")]
    return at_rate(ctx, on, "execute_sql", ["--sql-body", sql if named else "--= query\n" + sql], url, client, vus, duration, step)
