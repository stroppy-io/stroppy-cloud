pack(
    name = "stroppy/mpp",
    version = "0.1.11",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.10", "stroppy/postgres@v0": "0.7.13"},
    description = "Shared Greenplum-family topology, tuning and bootstrap configuration for mpp-builds images.",
    locales = "locales",
    exports = ["mpp.star"],
)
