load("stroppy/mpp@v0/mpp.star", "mpp_engine")

greengage = mpp_engine("Greengage", {
    "8.0.0-alpha.1": struct(tag = "greengage:8.0.0-alpha.1", legacy = False),
    "7.5.1": struct(tag = "greengage:7.5.1", legacy = False),
    "6.32.0": struct(tag = "greengage:6.32.0", legacy = True),
}, default = "7.5.1")
