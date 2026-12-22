pack(
    name = "stroppy/tpcc-ydb",
    version = "0.1.1",
    abi = 1,
    description = "TPC-C on YDB with storage and database nodes on machines of their own.",
    deps = {"stroppy/std@v1": "1.4.0"},
    exports = ["tpcc_ydb.star"],
    locales = "locales",
)
