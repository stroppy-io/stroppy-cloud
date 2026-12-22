pack(
    name = "stroppy/tpcc-picodata",
    version = "0.1.3",
    abi = 1,
    description = "TPC-C on a Picodata cluster behind HAProxy: what copies of the data cost.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["tpcc_picodata.star"],
    locales = "locales",
)
