pack(
    name = "stroppy/simple",
    version = "1.0.0",
    abi = 1,
    description = "Lookups and writes by key.",
    deps = {"stroppy/std@v1": "1.5.0"},
    exports = ["simple_server.star"],
    locales = "locales",
)
