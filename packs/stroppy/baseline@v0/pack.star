# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.28",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.22", "stroppy/mysql@v0": "0.1.23", "stroppy/orioledb@v0": "0.1.27", "stroppy/picodata@v0": "0.1.21", "stroppy/postgres@v0": "0.7.26", "stroppy/std@v0": "0.12.21", "stroppy/ydb@v0": "0.1.22"},
    exports = ["baseline.star"],
    locales = "locales",
)
