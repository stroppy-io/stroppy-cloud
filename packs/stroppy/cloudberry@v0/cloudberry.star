load("stroppy/mpp@v0/mpp.star", "mpp_engine")

cloudberry = mpp_engine("Cloudberry", {
    "2.1.0": struct(tag = "cloudberry:2.1.0-incubating@sha256:31b1c6ba0b571667d05c6abfda3d3959e22f5ebdb232602110b8d49d05b519c1", legacy = False),
}, default = "2.1.0")
