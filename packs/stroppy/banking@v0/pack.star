# The banking invariants: transfers between accounts, then the verify step checks that money and account tokens still add up. The catalog gives it to every engine but CockroachDB, which has no ROLLUP.
pack(
    name = "stroppy/banking",
    version = "0.1.25",
    abi = 1,
    description = "The banking invariants: transfers between accounts, then the verify step checks that money and account tokens still add up. The catalog gives it to every engine but CockroachDB, which has no ROLLUP.",
    deps = {"stroppy/cockroach@v0": "0.1.19", "stroppy/mysql@v0": "0.1.20", "stroppy/orioledb@v0": "0.1.24", "stroppy/picodata@v0": "0.1.18", "stroppy/postgres@v0": "0.7.23", "stroppy/std@v0": "0.12.18", "stroppy/ydb@v0": "0.1.19"},
    exports = ["banking.star"],
    locales = "locales",
)
