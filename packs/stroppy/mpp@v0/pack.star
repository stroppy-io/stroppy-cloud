pack(
    name = "stroppy/mpp",
    version = "0.1.5",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.5", "stroppy/postgres@v0": "0.7.7"},
    description = "Shared Greenplum-family topology, tuning and bootstrap configuration for mpp-builds images.",
    locales = "locales",
    exports = ["mpp.star"],
)
