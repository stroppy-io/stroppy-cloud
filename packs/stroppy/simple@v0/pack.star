# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.4",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.2", "stroppy/cockroach@v0": "0.1.2", "stroppy/greengage@v0": "0.1.2", "stroppy/greenplum@v0": "0.1.2", "stroppy/mysql@v0": "0.1.3", "stroppy/opengpdb@v0": "0.1.2", "stroppy/orioledb@v0": "0.1.3", "stroppy/picodata@v0": "0.1.2", "stroppy/postgres@v0": "0.7.3", "stroppy/std@v0": "0.12.2", "stroppy/warehousepg@v0": "0.1.2", "stroppy/ydb@v0": "0.1.3"},
    exports = ["simple.star"],
    locales = "locales",
)
