pack(
    name = "stroppy/tpcc-patroni",
    version = "0.2.2",
    abi = 1,
    description = "TPC-C on PostgreSQL under Patroni behind HAProxy: what synchronous standbys cost.",
    deps = {"stroppy/std@v1": "1.5.0"},
    exports = ["tpcc_patroni.star"],
    locales = "locales",
)
