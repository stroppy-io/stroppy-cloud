# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.8",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.4", "stroppy/mysql@v0": "0.1.5", "stroppy/orioledb@v0": "0.1.7", "stroppy/picodata@v0": "0.1.4", "stroppy/postgres@v0": "0.7.6", "stroppy/std@v0": "0.12.4", "stroppy/ydb@v0": "0.1.5"},
    exports = ["baseline.star"],
    locales = "locales",
)
