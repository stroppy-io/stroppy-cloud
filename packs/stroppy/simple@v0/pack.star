# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.16",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.12", "stroppy/cockroach@v0": "0.1.12", "stroppy/greengage@v0": "0.1.12", "stroppy/greenplum@v0": "0.1.12", "stroppy/mysql@v0": "0.1.13", "stroppy/opengpdb@v0": "0.1.12", "stroppy/orioledb@v0": "0.1.15", "stroppy/picodata@v0": "0.1.11", "stroppy/postgres@v0": "0.7.14", "stroppy/std@v0": "0.12.11", "stroppy/warehousepg@v0": "0.1.12", "stroppy/ydb@v0": "0.1.12"},
    exports = ["simple.star"],
    locales = "locales",
)
