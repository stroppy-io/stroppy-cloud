pack(
    name = "stroppy/garage",
    version = "0.1.12",
    abi = 1,
    description = "Garage on four nodes: three copies of every object, each on a different node, so it survives the loss of a node.",
    deps = {"stroppy/s3@v0": "0.1.12", "stroppy/std@v0": "0.12.19"},
    exports = ["garage.star"],
    locales = "locales",
)
