pack(
    name = "stroppy/banking",
    version = "1.0.1",
    abi = 1,
    description = "Transfers between accounts, then a check that no money was lost.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["banking_server.star"],
    locales = "locales",
)
