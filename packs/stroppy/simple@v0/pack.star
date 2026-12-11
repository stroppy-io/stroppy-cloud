# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.3",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.1", "stroppy/cockroach@v0": "0.1.1", "stroppy/greengage@v0": "0.1.1", "stroppy/greenplum@v0": "0.1.1", "stroppy/mysql@v0": "0.1.2", "stroppy/opengpdb@v0": "0.1.1", "stroppy/orioledb@v0": "0.1.2", "stroppy/picodata@v0": "0.1.1", "stroppy/postgres@v0": "0.7.2", "stroppy/std@v0": "0.12.1", "stroppy/warehousepg@v0": "0.1.1", "stroppy/ydb@v0": "0.1.2"},
    exports = ["simple.star"],
    locales = "locales",
)
