pack(
    name = "stroppy/s3",
    version = "0.1.13",
    abi = 1,
    description = "What an S3-compatible storage is to the LakeHouse tests: four storage nodes with four data disks each, a bucket, and a balancer on every client machine.",
    deps = {"stroppy/std@v0": "0.12.20"},
    exports = ["s3.star"],
    locales = "locales",
)
