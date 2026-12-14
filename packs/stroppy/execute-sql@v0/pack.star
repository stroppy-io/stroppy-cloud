# Arbitrary SQL as the workload: the body's `--= name` sections are the queries stroppy runs, a body without one runs as a single inline section, and a SQL file of stroppy's replaces the body. Every engine of the catalog runs it.
pack(
    name = "stroppy/execute-sql",
    version = "0.1.8",
    abi = 1,
    description = "Arbitrary SQL as the workload: the body's `--= name` sections are the queries stroppy runs, a body without one runs as a single inline section, and a SQL file of stroppy's replaces the body. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.4", "stroppy/cockroach@v0": "0.1.4", "stroppy/greengage@v0": "0.1.4", "stroppy/greenplum@v0": "0.1.4", "stroppy/mysql@v0": "0.1.5", "stroppy/opengpdb@v0": "0.1.4", "stroppy/orioledb@v0": "0.1.7", "stroppy/picodata@v0": "0.1.4", "stroppy/postgres@v0": "0.7.6", "stroppy/std@v0": "0.12.4", "stroppy/warehousepg@v0": "0.1.4", "stroppy/ydb@v0": "0.1.5"},
    exports = ["execute_sql.star"],
    locales = "locales",
)
