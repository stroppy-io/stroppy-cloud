# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.3",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.1", "stroppy/mysql@v0": "0.1.2", "stroppy/orioledb@v0": "0.1.2", "stroppy/picodata@v0": "0.1.1", "stroppy/postgres@v0": "0.7.2", "stroppy/std@v0": "0.12.1", "stroppy/ydb@v0": "0.1.2"},
    exports = ["baseline.star"],
    locales = "locales",
)
