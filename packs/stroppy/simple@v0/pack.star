# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.12",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.8", "stroppy/cockroach@v0": "0.1.8", "stroppy/greengage@v0": "0.1.8", "stroppy/greenplum@v0": "0.1.8", "stroppy/mysql@v0": "0.1.9", "stroppy/opengpdb@v0": "0.1.8", "stroppy/orioledb@v0": "0.1.11", "stroppy/picodata@v0": "0.1.7", "stroppy/postgres@v0": "0.7.10", "stroppy/std@v0": "0.12.7", "stroppy/warehousepg@v0": "0.1.8", "stroppy/ydb@v0": "0.1.8"},
    exports = ["simple.star"],
    locales = "locales",
)
