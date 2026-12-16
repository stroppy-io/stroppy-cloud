# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.13",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.9", "stroppy/mysql@v0": "0.1.10", "stroppy/orioledb@v0": "0.1.12", "stroppy/picodata@v0": "0.1.8", "stroppy/postgres@v0": "0.7.11", "stroppy/std@v0": "0.12.8", "stroppy/ydb@v0": "0.1.9"},
    exports = ["baseline.star"],
    locales = "locales",
)
