# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.0",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.0", "stroppy/cockroach@v0": "0.1.0", "stroppy/greengage@v0": "0.1.0", "stroppy/greenplum@v0": "0.1.0", "stroppy/mysql@v0": "0.1.0", "stroppy/opengpdb@v0": "0.1.0", "stroppy/orioledb@v0": "0.1.0", "stroppy/picodata@v0": "0.1.0", "stroppy/postgres@v0": "0.7.0", "stroppy/std@v0": "0.12.0", "stroppy/warehousepg@v0": "0.1.0", "stroppy/ydb@v0": "0.1.0"},
    exports = ["simple.star"],
    locales = "locales",
)
