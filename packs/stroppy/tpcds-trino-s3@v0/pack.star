pack(
    name = "stroppy/tpcds-trino-s3",
    version = "0.1.0",
    abi = 1,
    description = "One LakeHouse, five S3 storages: TPC-DS on Trino over Iceberg, the storage chosen at launch.",
    deps = {"stroppy/std@v1": "1.2.0"},
    exports = ["tpcds_trino_s3.star"],
    locales = "locales",
)
