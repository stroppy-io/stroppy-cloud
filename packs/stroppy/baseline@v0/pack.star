# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.21",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.15", "stroppy/mysql@v0": "0.1.16", "stroppy/orioledb@v0": "0.1.20", "stroppy/picodata@v0": "0.1.14", "stroppy/postgres@v0": "0.7.19", "stroppy/std@v0": "0.12.14", "stroppy/ydb@v0": "0.1.15"},
    exports = ["baseline.star"],
    locales = "locales",
)
