pack(
    name = "stroppy/cockroach",
    version = "0.1.0",
    abi = 1,
    description = "CockroachDB clusters: secure (TLS and certificate sign-in) or insecure, with a locality per node and optional HAProxy.",
    deps = {"stroppy/std@v0": "0.12.0"},
    exports = ["cockroach.star"],
    locales = "locales",
)
