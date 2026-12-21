pack(
    name = "stroppy/seaweedfs",
    version = "0.1.11",
    abi = 1,
    description = "SeaweedFS on four nodes: three masters, a volume server, a filer and an S3 gateway on every node, two copies of every volume on different nodes.",
    deps = {"stroppy/s3@v0": "0.1.11", "stroppy/std@v0": "0.12.18"},
    exports = ["seaweedfs.star"],
    locales = "locales",
)
