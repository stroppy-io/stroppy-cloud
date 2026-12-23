# SQL of the launch, over stroppy.
load("@test", "failure", "input")
load("stroppy/stroppy@v1", "at_rate", "stroppy")

fields = struct(
    sql = input.text("sql", default = "SELECT 1"),
)

statement_failed = failure("statement_failed")

def execute_once(ctx, on, url, client, statements, step, name):
    """Statements one after another, each once: name -> SQL. One that fails
    ends the run, for the work after it stands on it."""
    report = stroppy(ctx, on, "execute_sql", ["--sql-body", "\n".join(["--= %s\n%s" % one for one in statements.items()]),
                                             "--executor", "shared-iterations", "--iterations", "1", "--vus", "1"], step, client, url, name = name)
    wrong = report.data.get("errors", {}).get("terminal_errors", 0)
    if wrong > 0:
        ctx.fail(statement_failed, what = name, count = wrong)

def execute_sql(ctx, on, url, client, sql, vus, duration, step):
    """The given SQL, over and over. `--= name` starts a query of its own."""
    named = [line for line in sql.splitlines() if line.strip().startswith("--=")]
    return at_rate(ctx, on, "execute_sql", ["--sql-body", sql if named else "--= query\n" + sql], url, client, vus, duration, step)
