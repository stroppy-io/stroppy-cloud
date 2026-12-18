pack(
    name = "stroppy/cockroach",
    version = "0.1.11",
    abi = 1,
    description = "CockroachDB clusters: secure (TLS and certificate sign-in) or insecure, with a locality per node and optional HAProxy.",
    deps = {"stroppy/std@v0": "0.12.10"},
    exports = ["cockroach.star"],
    locales = "locales",
)
