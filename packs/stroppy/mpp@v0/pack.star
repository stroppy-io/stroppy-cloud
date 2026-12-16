pack(
    name = "stroppy/mpp",
    version = "0.1.9",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.8", "stroppy/postgres@v0": "0.7.11"},
    description = "Shared Greenplum-family topology, tuning and bootstrap configuration for mpp-builds images.",
    locales = "locales",
    exports = ["mpp.star"],
)
