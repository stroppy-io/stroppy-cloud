pack(
    name = "stroppy/cloudberry",
    version = "0.1.2",
    abi = 1,
    description = "Apache Cloudberry 2.1 (incubating): one coordinator and primary segments, without mirrors.",
    deps = {"stroppy/mpp@v0": "0.1.2"},
    exports = ["cloudberry.star"],
)
