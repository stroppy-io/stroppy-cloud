load("stroppy/mpp@v0/mpp.star", "mpp_engine")

cloudberry = mpp_engine("Cloudberry", {
    "2.1.0": struct(tag = "cloudberry:2.1.0-incubating", legacy = False),
}, default = "2.1.0")
