load("stroppy/mpp@v0/mpp.star", "mpp_engine")

greenplum = mpp_engine("Greenplum", {
    "7.1.0": struct(tag = "greenplum:7.1.0@sha256:3dc3788f52cdad0e3b382719e4621d068bc9010cc5bc2a96d0b2eef4c47fa76a", legacy = False),
    "6.27.1": struct(tag = "greenplum:6.27.1@sha256:98900f6dc33ac483bb89119f52670b689e84a72181f61d9f194ea9852894f6ca", legacy = True),
}, default = "7.1.0")
