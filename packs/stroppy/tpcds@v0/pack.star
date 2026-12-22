pack(
    name = "stroppy/tpcds",
    version = "0.1.0",
    abi = 1,
    description = "TPC-DS on one server of any database.",
    deps = {"stroppy/std@v1": "1.5.0"},
    exports = ["tpcds_server.star"],
    locales = "locales",
)
