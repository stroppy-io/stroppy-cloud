pack(
    name = "stroppy/lakehouse-tpcds",
    version = "0.1.11",
    abi = 1,
    description = "TPC-DS over Iceberg on an S3-compatible storage: stroppy loads the tables into the storage, then runs power, throughput and maintenance on the SQL engine.",
    deps = {
        "stroppy/std@v0": "0.12.10",
        "stroppy/s3@v0": "0.1.3",
        "stroppy/minio@v0": "0.1.3",
        "stroppy/ceph@v0": "0.1.3",
        "stroppy/garage@v0": "0.1.3",
        "stroppy/seaweedfs@v0": "0.1.3",
        "stroppy/s3r@v0": "0.1.1",
        "stroppy/lakehouse@v0": "0.1.6",
    },
    exports = ["tpcds.star"],
    locales = "locales",
)
