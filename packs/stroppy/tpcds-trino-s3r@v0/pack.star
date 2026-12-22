pack(
    name = "stroppy/tpcds-trino-s3r",
    version = "0.1.0",
    abi = 1,
    description = "TPC-DS on Trino over Iceberg tables in Picodata S3R, every query checked by Apache Ranger.",
    deps = {"stroppy/std@v1": "1.0.0"},
    exports = ["tpcds_trino_s3r.star"],
    locales = "locales",
)
