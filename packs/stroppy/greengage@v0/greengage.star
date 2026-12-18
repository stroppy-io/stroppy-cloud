load("stroppy/mpp@v0/mpp.star", "mpp_engine")

greengage = mpp_engine("Greengage", {
    "8.0.0-alpha.1": struct(tag = "greengage:8.0.0-alpha.1@sha256:55b3cc80feab911ec90304e6ec0d1030a7d756bd63c64433bcfe828e89c80071", legacy = False),
    "7.5.1": struct(tag = "greengage:7.5.1@sha256:4b43daf101b75a0f1ede061f78a2b1f7686a002afdc038c33c4bff2ab4e48797", legacy = False),
    "6.32.0": struct(tag = "greengage:6.32.0@sha256:8825741d9d5bac20f774b3c341bd5cf8bf8975c9dbdd973d762b8a516c20ac49", legacy = True),
}, default = "7.5.1")
