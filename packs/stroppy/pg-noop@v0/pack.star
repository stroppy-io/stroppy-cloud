# stroppy/pg-noop: the PostgreSQL-protocol blackhole of the old catalog as a
# launchable package, the official images by digest.
pack(
    name = "stroppy/pg-noop",
    version = "0.1.15",
    abi = 1,
    description = "pg-noop, the PostgreSQL-protocol server that acknowledges everything: the driver-side ceiling on the noop and pg-noop drivers. The io_uring profile runs only on new disposable machines.",
    deps = {"stroppy/std@v0": "0.12.13"},
    exports = ["pg_noop.star"],
    locales = "locales",
)
