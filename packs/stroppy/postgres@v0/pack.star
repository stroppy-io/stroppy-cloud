# stroppy/postgres: PostgreSQL as the database under test, over std.
pack(
    name = "stroppy/postgres",
    version = "0.6.0",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.0"},
    exports = ["postgres.star"],
)
