pack(
    name = "stroppy/tpcc-mysql",
    version = "0.1.0",
    abi = 1,
    description = "TPC-C on MySQL: what keeping copies of the data costs, and what ProxySQL adds.",
    deps = {"stroppy/std@v1": "1.3.0"},
    exports = ["tpcc_mysql.star"],
    locales = "locales",
)
