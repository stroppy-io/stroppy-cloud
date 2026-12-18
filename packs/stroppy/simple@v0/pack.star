# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.24",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.20", "stroppy/cockroach@v0": "0.1.18", "stroppy/greengage@v0": "0.1.20", "stroppy/greenplum@v0": "0.1.20", "stroppy/mysql@v0": "0.1.19", "stroppy/opengpdb@v0": "0.1.20", "stroppy/orioledb@v0": "0.1.23", "stroppy/picodata@v0": "0.1.17", "stroppy/postgres@v0": "0.7.22", "stroppy/std@v0": "0.12.17", "stroppy/warehousepg@v0": "0.1.20", "stroppy/ydb@v0": "0.1.18"},
    exports = ["simple.star"],
    locales = "locales",
)
