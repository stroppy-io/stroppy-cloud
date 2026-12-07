load("stroppy/mpp@v0/mpp.star", "mpp_engine")

greenplum = mpp_engine("Greenplum", {
    "7.1.0": struct(tag = "greenplum:7.1.0", legacy = False),
    "6.27.1": struct(tag = "greenplum:6.27.1", legacy = True),
}, default = "7.1.0")
