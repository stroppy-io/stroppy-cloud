pack(
    name = "stroppy/mpp",
    version = "0.1.2",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.2"},
    description = "Shared Greenplum-family topology, tuning and bootstrap configuration for mpp-builds images.",
    locales = "locales",
    exports = ["mpp.star"],
)
