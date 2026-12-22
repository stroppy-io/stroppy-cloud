pack(
    name = "stroppy/baseline",
    version = "1.0.1",
    abi = 1,
    description = "A short read and write transaction over one table.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["baseline_server.star"],
    locales = "locales",
)
