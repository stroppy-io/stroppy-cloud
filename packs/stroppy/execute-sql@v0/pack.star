# Arbitrary SQL as the workload: the body's `--= name` sections are the queries stroppy runs, a body without one runs as a single inline section, and a SQL file of stroppy's replaces the body. Every engine of the catalog runs it.
pack(
    name = "stroppy/execute-sql",
    version = "0.1.25",
    abi = 1,
    description = "Arbitrary SQL as the workload: the body's `--= name` sections are the queries stroppy runs, a body without one runs as a single inline section, and a SQL file of stroppy's replaces the body. Every engine of the catalog runs it.",
    deps = {"stroppy/cloudberry@v0": "0.1.21", "stroppy/cockroach@v0": "0.1.19", "stroppy/greengage@v0": "0.1.21", "stroppy/greenplum@v0": "0.1.21", "stroppy/mysql@v0": "0.1.20", "stroppy/opengpdb@v0": "0.1.21", "stroppy/orioledb@v0": "0.1.24", "stroppy/picodata@v0": "0.1.18", "stroppy/postgres@v0": "0.7.23", "stroppy/std@v0": "0.12.18", "stroppy/warehousepg@v0": "0.1.21", "stroppy/ydb@v0": "0.1.19"},
    exports = ["execute_sql.star"],
    locales = "locales",
)
