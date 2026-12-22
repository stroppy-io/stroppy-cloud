pack(
    name = "stroppy/pgbench",
    version = "0.1.1",
    abi = 1,
    description = "PostgreSQL's own pgbench against one server: a test without stroppy, to copy and change.",
    deps = {"stroppy/std@v1": "1.1.0"},
    exports = ["pgbench.star"],
    locales = "locales",
)
