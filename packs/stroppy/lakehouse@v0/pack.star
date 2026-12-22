pack(
    name = "stroppy/lakehouse",
    version = "0.1.18",
    abi = 1,
    description = "The query side of a LakeHouse over S3: an Iceberg REST catalog, a SQL engine on three nodes and Apache Ranger checking every query.",
    deps = {"stroppy/s3@v0": "0.1.14", "stroppy/std@v0": "0.12.21"},
    exports = ["lakehouse.star"],
    locales = "locales",
)
