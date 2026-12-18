# TPC-B on every engine of the catalog: stroppy loads the branches and
# measures the Bank teller transactions over them; stored procedures only
# where the engine has a procedure dialect.
pack(
    name = "stroppy/postgres-tpcb",
    version = "0.1.18",
    abi = 1,
    description = "TPC-B on every engine of the catalog: raw transactions (tpcb/tx), or stored procedures (tpcb/procs) on PostgreSQL, OrioleDB, MySQL, MariaDB and CockroachDB, over the branches stroppy loads; the load is a step of its own.",
    deps = {"stroppy/cockroach@v0": "0.1.13", "stroppy/mysql@v0": "0.1.14", "stroppy/orioledb@v0": "0.1.17", "stroppy/picodata@v0": "0.1.12", "stroppy/postgres@v0": "0.7.16", "stroppy/std@v0": "0.12.12", "stroppy/ydb@v0": "0.1.13"},
    exports = ["tpcb.star"],
    locales = "locales",
)
