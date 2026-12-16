# TPC-B on every engine of the catalog: stroppy loads the branches and
# measures the Bank teller transactions over them; stored procedures only
# where the engine has a procedure dialect.
pack(
    name = "stroppy/postgres-tpcb",
    version = "0.1.13",
    abi = 1,
    description = "TPC-B on every engine of the catalog: raw transactions (tpcb/tx), or stored procedures (tpcb/procs) on PostgreSQL, OrioleDB, MySQL, MariaDB and CockroachDB, over the branches stroppy loads; the load is a step of its own.",
    deps = {"stroppy/cockroach@v0": "0.1.9", "stroppy/mysql@v0": "0.1.10", "stroppy/orioledb@v0": "0.1.12", "stroppy/picodata@v0": "0.1.8", "stroppy/postgres@v0": "0.7.11", "stroppy/std@v0": "0.12.8", "stroppy/ydb@v0": "0.1.9"},
    exports = ["tpcb.star"],
    locales = "locales",
)
