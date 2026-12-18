# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.20",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.16", "stroppy/cockroach@v0": "0.1.14", "stroppy/greengage@v0": "0.1.16", "stroppy/greenplum@v0": "0.1.16", "stroppy/mysql@v0": "0.1.15", "stroppy/opengpdb@v0": "0.1.16", "stroppy/orioledb@v0": "0.1.19", "stroppy/picodata@v0": "0.1.13", "stroppy/postgres@v0": "0.7.18", "stroppy/std@v0": "0.12.13", "stroppy/warehousepg@v0": "0.1.16", "stroppy/ydb@v0": "0.1.14"},
    exports = ["simple.star"],
    locales = "locales",
)
