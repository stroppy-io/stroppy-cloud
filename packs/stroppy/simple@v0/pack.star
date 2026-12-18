# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.22",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.18", "stroppy/cockroach@v0": "0.1.16", "stroppy/greengage@v0": "0.1.18", "stroppy/greenplum@v0": "0.1.18", "stroppy/mysql@v0": "0.1.17", "stroppy/opengpdb@v0": "0.1.18", "stroppy/orioledb@v0": "0.1.21", "stroppy/picodata@v0": "0.1.15", "stroppy/postgres@v0": "0.7.20", "stroppy/std@v0": "0.12.15", "stroppy/warehousepg@v0": "0.1.18", "stroppy/ydb@v0": "0.1.16"},
    exports = ["simple.star"],
    locales = "locales",
)
