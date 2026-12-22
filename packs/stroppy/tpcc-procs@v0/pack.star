# TPC-C through stored procedures on the engines whose procedure dialects
# stroppy carries: PostgreSQL, OrioleDB, MySQL/MariaDB and CockroachDB.
pack(
    name = "stroppy/tpcc-procs",
    version = "0.1.27",
    abi = 1,
    description = "TPC-C through stored procedures (tpcc/procs) on PostgreSQL, OrioleDB, MySQL, MariaDB and CockroachDB: stroppy loads the warehouses, creates the procedures and measures; tpmC is recorded only from stroppy's compliance report.",
    deps = {"stroppy/cockroach@v0": "0.1.21", "stroppy/mysql@v0": "0.1.22", "stroppy/orioledb@v0": "0.1.26", "stroppy/postgres@v0": "0.7.25", "stroppy/std@v0": "0.12.20"},
    exports = ["tpcc_procs.star"],
    locales = "locales",
)
