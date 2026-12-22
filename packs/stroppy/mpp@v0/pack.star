pack(
    name = "stroppy/mpp",
    version = "0.1.24",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.21", "stroppy/postgres@v0": "0.7.26"},
    description = "Shared Greenplum-family topology, tuning and bootstrap configuration for mpp-builds images.",
    locales = "locales",
    exports = ["mpp.star"],
)
