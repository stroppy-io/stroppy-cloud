pack(
    name = "stroppy/tpcc-orioledb",
    version = "0.1.0",
    abi = 1,
    description = "TPC-C on PostgreSQL with OrioleDB tables, one server.",
    deps = {"stroppy/std@v1": "1.4.0"},
    exports = ["tpcc_orioledb.star"],
    locales = "locales",
)
