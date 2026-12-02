# TPC-C on PostgreSQL with replicas: stroppy loads the warehouses, warms
# the base up and measures.
pack(
    name = "stroppy/postgres-tpcc",
    version = "0.4.0",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.0", "stroppy/postgres@v0": "0.6.0"},
    exports = ["tpcc.star"],
    locales = "locales",
)
