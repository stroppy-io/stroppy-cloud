# TPC-H on every engine of the catalog: the legacy pass, and on PostgreSQL,
# OrioleDB, MySQL, MariaDB and CockroachDB the named execution modes of
# stroppy 6.6.0, one test each.
pack(
    name = "stroppy/postgres-tpch",
    version = "0.1.6",
    abi = 1,
    description = "TPC-H on every engine of the catalog: the legacy query pass; on PostgreSQL, OrioleDB, MySQL, MariaDB and CockroachDB also a named mode of stroppy 6.6 — power, throughput or the full schedule; QphH@SF is recorded only when stroppy reports it for a complete valid run.",
    deps = {"stroppy/cloudberry@v0": "0.1.3", "stroppy/cockroach@v0": "0.1.3", "stroppy/greengage@v0": "0.1.3", "stroppy/greenplum@v0": "0.1.3", "stroppy/mysql@v0": "0.1.4", "stroppy/opengpdb@v0": "0.1.3", "stroppy/orioledb@v0": "0.1.4", "stroppy/picodata@v0": "0.1.3", "stroppy/postgres@v0": "0.7.4", "stroppy/std@v0": "0.12.3", "stroppy/warehousepg@v0": "0.1.3", "stroppy/ydb@v0": "0.1.4"},
    exports = ["tpch.star"],
    locales = "locales",
)
