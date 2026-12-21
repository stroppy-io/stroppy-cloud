pack(
    name = "stroppy/ceph",
    version = "0.1.11",
    abi = 1,
    description = "Ceph RGW on four nodes: three monitors, an OSD per disk, a gateway on every node, the data pool erasure-coded 2+2 with one chunk per host, so it survives the loss of a node.",
    deps = {"stroppy/s3@v0": "0.1.11", "stroppy/std@v0": "0.12.18"},
    exports = ["ceph.star"],
    locales = "locales",
)
