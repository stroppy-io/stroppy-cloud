# stroppy/postgres: PostgreSQL as the database under test, over std.
pack(
    name = "stroppy/postgres",
    version = "0.7.13",
    abi = 1,
    description = "PostgreSQL as the database under test: the stand of a topology, the client entry, a server's settings from its machine and the workload.",
    deps = {"stroppy/std@v0": "0.12.10"},
    exports = ["postgres.star"],
    locales = "locales",
)
