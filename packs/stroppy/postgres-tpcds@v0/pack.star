# TPC-DS on every engine of the catalog but CockroachDB: the legacy pass,
# and on PostgreSQL, OrioleDB, MySQL and MariaDB the query streams and the
# benchmark sequence of stroppy 6.6.0, one test each.
pack(
    name = "stroppy/postgres-tpcds",
    version = "0.1.28",
    abi = 1,
    description = "TPC-DS on every engine of the catalog but CockroachDB: the legacy query pass with validated answers; on PostgreSQL, OrioleDB, MySQL and MariaDB also the query streams, or the benchmark sequence (load, power, two throughput and two maintenance tests); QphDS@SF is recorded only when stroppy reports it.",
    deps = {"stroppy/cloudberry@v0": "0.1.22", "stroppy/greengage@v0": "0.1.22", "stroppy/greenplum@v0": "0.1.22", "stroppy/mysql@v0": "0.1.21", "stroppy/opengpdb@v0": "0.1.22", "stroppy/orioledb@v0": "0.1.25", "stroppy/picodata@v0": "0.1.19", "stroppy/postgres@v0": "0.7.24", "stroppy/std@v0": "0.12.19", "stroppy/warehousepg@v0": "0.1.22", "stroppy/ydb@v0": "0.1.20"},
    exports = ["tpcds.star"],
    locales = "locales",
)
