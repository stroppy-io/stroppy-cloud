# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.13",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.9", "stroppy/cockroach@v0": "0.1.9", "stroppy/greengage@v0": "0.1.9", "stroppy/greenplum@v0": "0.1.9", "stroppy/mysql@v0": "0.1.10", "stroppy/opengpdb@v0": "0.1.9", "stroppy/orioledb@v0": "0.1.12", "stroppy/picodata@v0": "0.1.8", "stroppy/postgres@v0": "0.7.11", "stroppy/std@v0": "0.12.8", "stroppy/warehousepg@v0": "0.1.9", "stroppy/ydb@v0": "0.1.9"},
    exports = ["simple.star"],
    locales = "locales",
)
