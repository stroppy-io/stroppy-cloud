# TPC-C through stored procedures on the engines whose procedure dialects
# stroppy carries: PostgreSQL, OrioleDB, MySQL/MariaDB and CockroachDB.
pack(
    name = "stroppy/tpcc-procs",
    version = "0.1.15",
    abi = 1,
    description = "TPC-C through stored procedures (tpcc/procs) on PostgreSQL, OrioleDB, MySQL, MariaDB and CockroachDB: stroppy loads the warehouses, creates the procedures and measures; tpmC is recorded only from stroppy's compliance report.",
    deps = {"stroppy/cockroach@v0": "0.1.11", "stroppy/mysql@v0": "0.1.12", "stroppy/orioledb@v0": "0.1.14", "stroppy/postgres@v0": "0.7.13", "stroppy/std@v0": "0.12.10"},
    exports = ["tpcc_procs.star"],
    locales = "locales",
)
