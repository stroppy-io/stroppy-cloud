pack(
    name = "stroppy/tpcc",
    version = "0.1.1",
    abi = 1,
    description = "TPC-C on one server of any database.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["tpcc_server.star"],
    locales = "locales",
)
