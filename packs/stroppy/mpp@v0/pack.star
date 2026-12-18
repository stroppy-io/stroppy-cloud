pack(
    name = "stroppy/mpp",
    version = "0.1.20",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.17", "stroppy/postgres@v0": "0.7.22"},
    description = "Shared Greenplum-family topology, tuning and bootstrap configuration for mpp-builds images.",
    locales = "locales",
    exports = ["mpp.star"],
)
