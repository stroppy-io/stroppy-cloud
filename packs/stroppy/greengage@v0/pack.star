pack(
    name = "stroppy/greengage",
    version = "0.1.23",
    abi = 1,
    description = "Greengage 6, 7 and 8 prerelease: one coordinator and primary segments, without mirrors.",
    deps = {"stroppy/mpp@v0": "0.1.23"},
    exports = ["greengage.star"],
)
