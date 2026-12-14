# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.10",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.6", "stroppy/mysql@v0": "0.1.7", "stroppy/orioledb@v0": "0.1.9", "stroppy/picodata@v0": "0.1.5", "stroppy/postgres@v0": "0.7.8", "stroppy/std@v0": "0.12.5", "stroppy/ydb@v0": "0.1.6"},
    exports = ["baseline.star"],
    locales = "locales",
)
