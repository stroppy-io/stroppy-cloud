# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.10",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.6", "stroppy/cockroach@v0": "0.1.6", "stroppy/greengage@v0": "0.1.6", "stroppy/greenplum@v0": "0.1.6", "stroppy/mysql@v0": "0.1.7", "stroppy/opengpdb@v0": "0.1.6", "stroppy/orioledb@v0": "0.1.9", "stroppy/picodata@v0": "0.1.5", "stroppy/postgres@v0": "0.7.8", "stroppy/std@v0": "0.12.5", "stroppy/warehousepg@v0": "0.1.6", "stroppy/ydb@v0": "0.1.6"},
    exports = ["simple.star"],
    locales = "locales",
)
