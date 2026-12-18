# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.22",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.16", "stroppy/mysql@v0": "0.1.17", "stroppy/orioledb@v0": "0.1.21", "stroppy/picodata@v0": "0.1.15", "stroppy/postgres@v0": "0.7.20", "stroppy/std@v0": "0.12.15", "stroppy/ydb@v0": "0.1.16"},
    exports = ["baseline.star"],
    locales = "locales",
)
