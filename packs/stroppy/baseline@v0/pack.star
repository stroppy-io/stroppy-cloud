# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.1",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.0", "stroppy/mysql@v0": "0.1.1", "stroppy/orioledb@v0": "0.1.0", "stroppy/picodata@v0": "0.1.0", "stroppy/postgres@v0": "0.7.0", "stroppy/std@v0": "0.12.0", "stroppy/ydb@v0": "0.1.1"},
    exports = ["baseline.star"],
    locales = "locales",
)
