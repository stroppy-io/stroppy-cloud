# TPC-H on every engine of the catalog: the legacy pass, and on PostgreSQL,
# OrioleDB, MySQL, MariaDB and CockroachDB the named execution modes of
# stroppy 6.6.0, one test each.
pack(
    name = "stroppy/postgres-tpch",
    version = "0.1.26",
    abi = 1,
    description = "TPC-H on every engine of the catalog: the legacy query pass; on PostgreSQL, OrioleDB, MySQL, MariaDB and CockroachDB also a named mode of stroppy 6.6 — power, throughput or the full schedule; QphH@SF is recorded only when stroppy reports it for a complete valid run.",
    deps = {"stroppy/cloudberry@v0": "0.1.21", "stroppy/cockroach@v0": "0.1.19", "stroppy/greengage@v0": "0.1.21", "stroppy/greenplum@v0": "0.1.21", "stroppy/mysql@v0": "0.1.20", "stroppy/opengpdb@v0": "0.1.21", "stroppy/orioledb@v0": "0.1.24", "stroppy/picodata@v0": "0.1.18", "stroppy/postgres@v0": "0.7.23", "stroppy/std@v0": "0.12.18", "stroppy/warehousepg@v0": "0.1.21", "stroppy/ydb@v0": "0.1.19"},
    exports = ["tpch.star"],
    locales = "locales",
)
