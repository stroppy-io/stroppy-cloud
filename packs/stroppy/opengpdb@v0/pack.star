pack(
    name = "stroppy/opengpdb",
    version = "0.1.10",
    abi = 1,
    description = "OpenGPDB 6: one coordinator and primary segments, without mirrors.",
    deps = {"stroppy/mpp@v0": "0.1.10"},
    exports = ["opengpdb.star"],
)
