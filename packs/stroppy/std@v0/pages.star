# Common columns of the run table: packages on std share them, so their
# rows line up.
load("@ui", "column")

cols = struct(
    subject = column("subject"),
    workload = column("workload"),   # `load` is a Starlark keyword, so not cols.load
    result = column("result"),
    p99 = column("p99"),
    errors = column("errors"),
)
