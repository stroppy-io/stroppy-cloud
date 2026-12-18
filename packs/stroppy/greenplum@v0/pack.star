pack(
    name = "stroppy/greenplum",
    version = "0.1.20",
    abi = 1,
    description = "Greenplum 6 and 7: one coordinator and primary segments, without mirrors.",
    deps = {"stroppy/mpp@v0": "0.1.20"},
    exports = ["greenplum.star"],
)
