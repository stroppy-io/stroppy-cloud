pack(
    name = "stroppy/tpcc-cockroach",
    version = "0.1.2",
    abi = 1,
    description = "TPC-C on a CockroachDB cluster behind HAProxy.",
    deps = {"stroppy/std@v1": "1.5.0"},
    exports = ["tpcc_cockroach.star"],
    locales = "locales",
)
