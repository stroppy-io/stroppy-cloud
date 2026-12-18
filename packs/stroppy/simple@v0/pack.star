# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.19",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.15", "stroppy/cockroach@v0": "0.1.13", "stroppy/greengage@v0": "0.1.15", "stroppy/greenplum@v0": "0.1.15", "stroppy/mysql@v0": "0.1.14", "stroppy/opengpdb@v0": "0.1.15", "stroppy/orioledb@v0": "0.1.18", "stroppy/picodata@v0": "0.1.12", "stroppy/postgres@v0": "0.7.17", "stroppy/std@v0": "0.12.12", "stroppy/warehousepg@v0": "0.1.15", "stroppy/ydb@v0": "0.1.13"},
    exports = ["simple.star"],
    locales = "locales",
)
