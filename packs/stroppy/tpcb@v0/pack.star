pack(
    name = "stroppy/tpcb",
    version = "0.1.1",
    abi = 1,
    description = "TPC-B on one server of any database.",
    deps = {"stroppy/std@v1": "1.6.0"},
    exports = ["tpcb_server.star"],
    locales = "locales",
)
