# The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.
pack(
    name = "stroppy/baseline",
    version = "0.1.24",
    abi = 1,
    description = "The baseline workload: a probe table of so many rows, then the baseline mix over it. Every engine of the catalog runs it.",
    deps = {"stroppy/cockroach@v0": "0.1.18", "stroppy/mysql@v0": "0.1.19", "stroppy/orioledb@v0": "0.1.23", "stroppy/picodata@v0": "0.1.17", "stroppy/postgres@v0": "0.7.22", "stroppy/std@v0": "0.12.17", "stroppy/ydb@v0": "0.1.18"},
    exports = ["baseline.star"],
    locales = "locales",
)
