# TPC-C: on PostgreSQL with replicas, with the run's own measures and pages;
# on every other engine of the catalog through the shared benchmark.
pack(
    name = "stroppy/postgres-tpcc",
    version = "0.4.21",
    abi = 1,
    description = "TPC-C: stroppy loads the warehouses, warms the base up and measures. On PostgreSQL with replicas, with the run's own measures and pages; on every other engine of the catalog through the shared benchmark.",
    deps = {"stroppy/cockroach@v0": "0.1.15", "stroppy/mysql@v0": "0.1.16", "stroppy/orioledb@v0": "0.1.20", "stroppy/picodata@v0": "0.1.14", "stroppy/postgres@v0": "0.7.19", "stroppy/std@v0": "0.12.14", "stroppy/ydb@v0": "0.1.15"},
    exports = ["tpcc.star"],
    locales = "locales",
)
