# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.25",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.19", "stroppy/mysql@v0": "0.1.20", "stroppy/orioledb@v0": "0.1.24", "stroppy/picodata@v0": "0.1.18", "stroppy/postgres@v0": "0.7.23", "stroppy/std@v0": "0.12.18", "stroppy/ydb@v0": "0.1.19"},
    exports = ["baseline.star"],
    locales = "locales",
)
