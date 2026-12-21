pack(
    name = "stroppy/minio",
    version = "0.1.13",
    abi = 1,
    description = "MinIO on four nodes: one erasure set over sixteen drives, 12 data and 4 parity, survives the loss of a node.",
    deps = {"stroppy/s3@v0": "0.1.11", "stroppy/std@v0": "0.12.18"},
    exports = ["minio.star"],
    locales = "locales",
)
