# The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.
pack(
    name = "stroppy/simple",
    version = "0.1.27",
    abi = 1,
    description = "The simple key-value workload: stroppy loads a key-value table and measures point lookups and writes. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.23", "stroppy/cockroach@v0": "0.1.21", "stroppy/greengage@v0": "0.1.23", "stroppy/greenplum@v0": "0.1.23", "stroppy/mysql@v0": "0.1.22", "stroppy/opengpdb@v0": "0.1.23", "stroppy/orioledb@v0": "0.1.26", "stroppy/picodata@v0": "0.1.20", "stroppy/postgres@v0": "0.7.25", "stroppy/std@v0": "0.12.20", "stroppy/warehousepg@v0": "0.1.23", "stroppy/ydb@v0": "0.1.21"},
    exports = ["simple.star"],
    locales = "locales",
)
