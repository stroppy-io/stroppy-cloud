# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.21",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.17", "stroppy/cockroach@v0": "0.1.15", "stroppy/greengage@v0": "0.1.17", "stroppy/greenplum@v0": "0.1.17", "stroppy/mysql@v0": "0.1.16", "stroppy/opengpdb@v0": "0.1.17", "stroppy/orioledb@v0": "0.1.20", "stroppy/picodata@v0": "0.1.14", "stroppy/postgres@v0": "0.7.19", "stroppy/std@v0": "0.12.14", "stroppy/warehousepg@v0": "0.1.17", "stroppy/ydb@v0": "0.1.15"},
    exports = ["simple.star"],
    locales = "locales",
)
