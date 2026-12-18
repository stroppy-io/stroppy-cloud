pack(
    name = "stroppy/mpp",
    version = "0.1.17",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.14", "stroppy/postgres@v0": "0.7.19"},
    description = "Shared Greenplum-family topology, tuning and bootstrap configuration for mpp-builds images.",
    locales = "locales",
    exports = ["mpp.star"],
)
