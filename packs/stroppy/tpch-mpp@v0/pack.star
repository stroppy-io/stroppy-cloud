pack(
    name = "stroppy/tpch-mpp",
    version = "0.1.0",
    abi = 1,
    description = "TPC-H on Greenplum, Greengage, WarehousePG, OpenGPDB and Cloudberry: a coordinator and segment hosts.",
    deps = {"stroppy/std@v1": "1.4.0"},
    exports = ["tpch_mpp.star"],
    locales = "locales",
)
