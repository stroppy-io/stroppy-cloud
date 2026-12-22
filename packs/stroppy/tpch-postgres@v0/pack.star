pack(
    name = "stroppy/tpch-postgres",
    version = "0.1.0",
    abi = 1,
    description = "TPC-H on one PostgreSQL server.",
    deps = {"stroppy/std@v1": "1.4.0"},
    exports = ["tpch_postgres.star"],
    locales = "locales",
)
