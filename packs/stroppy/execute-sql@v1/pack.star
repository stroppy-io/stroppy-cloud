pack(
    name = "stroppy/execute-sql",
    version = "1.0.0",
    abi = 1,
    description = "Your own SQL as the load.",
    deps = {"stroppy/std@v1": "1.5.0"},
    exports = ["execute_sql_server.star"],
    locales = "locales",
)
