pack(
    name = "stroppy/pgbench",
    version = "0.2.3",
    abi = 1,
    description = "PostgreSQL's own pgbench against one server: a test without stroppy, to copy and change.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["pgbench.star"],
    locales = "locales",
)
