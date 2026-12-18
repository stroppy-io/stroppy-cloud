pack(
    name = "stroppy/ydb",
    version = "0.1.14",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.13"},
    description = "Self-hosted YDB: storage and database nodes, with or without erasure-coded redundancy, over plain gRPC or TLS, with optional HAProxy.",
    exports = ["ydb.star"],
    locales = "locales",
)
