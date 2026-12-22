pack(
    name = "stroppy/tpcc-mariadb",
    version = "0.1.3",
    abi = 1,
    description = "TPC-C on MariaDB: what keeping copies of the data costs, and what ProxySQL adds.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["tpcc_mariadb.star"],
    locales = "locales",
)
