pack(
    name = "stroppy/s3r",
    version = "0.1.11",
    abi = 1,
    description = "Picodata S3R on four nodes: one replicaset of four instances, objects erasure-coded 2+2 over the sixteen disks, so it survives the loss of a node.",
    deps = {"stroppy/s3@v0": "0.1.11", "stroppy/std@v0": "0.12.18"},
    exports = ["s3r.star"],
    locales = "locales",
)
