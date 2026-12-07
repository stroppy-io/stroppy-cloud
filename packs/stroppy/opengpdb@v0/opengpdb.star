load("stroppy/mpp@v0/mpp.star", "mpp_engine")

opengpdb = mpp_engine("OpenGPDB", {
    "6.30.2": struct(tag = "opengpdb:6.30.2", legacy = True),
}, default = "6.30.2")
