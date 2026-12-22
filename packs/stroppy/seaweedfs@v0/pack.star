pack(
    name = "stroppy/seaweedfs",
    version = "0.1.13",
    abi = 1,
    description = "SeaweedFS on four nodes: three masters, a volume server, a filer and an S3 gateway on every node, two copies of every volume on different nodes.",
    deps = {"stroppy/s3@v0": "0.1.13", "stroppy/std@v0": "0.12.20"},
    exports = ["seaweedfs.star"],
    locales = "locales",
)
