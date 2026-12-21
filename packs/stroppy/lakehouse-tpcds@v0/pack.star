pack(
    name = "stroppy/lakehouse-tpcds",
    version = "0.1.23",
    abi = 1,
    description = "TPC-DS over Iceberg on an S3-compatible storage: stroppy loads the tables into the storage, then runs power, throughput and maintenance on the SQL engine.",
    deps = {
        "stroppy/std@v0": "0.12.19",
        "stroppy/s3@v0": "0.1.12",
        "stroppy/minio@v0": "0.1.14",
        "stroppy/ceph@v0": "0.1.12",
        "stroppy/garage@v0": "0.1.12",
        "stroppy/seaweedfs@v0": "0.1.12",
        "stroppy/s3r@v0": "0.1.12",
        "stroppy/lakehouse@v0": "0.1.16",
    },
    exports = ["tpcds.star"],
    locales = "locales",
)
