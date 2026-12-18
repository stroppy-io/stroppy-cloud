# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.23",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.19", "stroppy/cockroach@v0": "0.1.17", "stroppy/greengage@v0": "0.1.19", "stroppy/greenplum@v0": "0.1.19", "stroppy/mysql@v0": "0.1.18", "stroppy/opengpdb@v0": "0.1.19", "stroppy/orioledb@v0": "0.1.22", "stroppy/picodata@v0": "0.1.16", "stroppy/postgres@v0": "0.7.21", "stroppy/std@v0": "0.12.16", "stroppy/warehousepg@v0": "0.1.19", "stroppy/ydb@v0": "0.1.17"},
    exports = ["simple.star"],
    locales = "locales",
)
