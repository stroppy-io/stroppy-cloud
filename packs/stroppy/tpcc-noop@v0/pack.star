pack(
    name = "stroppy/tpcc-noop",
    version = "0.1.0",
    abi = 1,
    description = "TPC-C against pg-noop, which stores nothing: how much the load itself can give.",
    deps = {"stroppy/std@v1": "1.4.0"},
    exports = ["tpcc_noop.star"],
    locales = "locales",
)
