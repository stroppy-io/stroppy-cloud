# TPC-H on every engine of the catalog: the legacy pass, and on PostgreSQL,
# OrioleDB, MySQL, MariaDB and CockroachDB the named execution modes of
# stroppy 6.6.0, one test each.
pack(
    name = "stroppy/postgres-tpch",
    version = "0.1.23",
    abi = 1,
    description = "TPC-H on every engine of the catalog: the legacy query pass; on PostgreSQL, OrioleDB, MySQL, MariaDB and CockroachDB also a named mode of stroppy 6.6 — power, throughput or the full schedule; QphH@SF is recorded only when stroppy reports it for a complete valid run.",
    deps = {"stroppy/cloudberry@v0": "0.1.18", "stroppy/cockroach@v0": "0.1.16", "stroppy/greengage@v0": "0.1.18", "stroppy/greenplum@v0": "0.1.18", "stroppy/mysql@v0": "0.1.17", "stroppy/opengpdb@v0": "0.1.18", "stroppy/orioledb@v0": "0.1.21", "stroppy/picodata@v0": "0.1.15", "stroppy/postgres@v0": "0.7.20", "stroppy/std@v0": "0.12.15", "stroppy/warehousepg@v0": "0.1.18", "stroppy/ydb@v0": "0.1.16"},
    exports = ["tpch.star"],
    locales = "locales",
)
