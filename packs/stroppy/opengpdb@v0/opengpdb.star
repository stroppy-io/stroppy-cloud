load("stroppy/mpp@v0/mpp.star", "mpp_engine")

opengpdb = mpp_engine("OpenGPDB", {
    "6.30.2": struct(tag = "opengpdb:6.30.2@sha256:4be443c8967d1896e61e5fa35428faccc631bb9801fe30b2c527d1dc07d1931c", legacy = True),
}, default = "6.30.2")
