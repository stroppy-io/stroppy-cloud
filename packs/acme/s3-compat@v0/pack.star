# acme/s3-compat: S3 server compatibility proven with ceph/s3-tests. Only
# core primitives: no stroppy and no std here.
pack(
    name = "acme/s3-compat",
    version = "0.1.0",
    abi = 1,
    description = "S3 server compatibility checked with ceph/s3-tests.",
    exports = ["s3compat.star"],
    locales = "locales",
)
