pack(
    name = "stroppy/tpch",
    version = "0.1.1",
    abi = 1,
    description = "TPC-H on one server of any database.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["tpch_server.star"],
    locales = "locales",
)
