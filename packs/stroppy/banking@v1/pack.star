pack(
    name = "stroppy/banking",
    version = "1.0.0",
    abi = 1,
    description = "Transfers between accounts, then a check that no money was lost.",
    deps = {"stroppy/std@v1": "1.5.0"},
    exports = ["banking_server.star"],
    locales = "locales",
)
