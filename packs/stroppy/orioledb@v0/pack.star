# stroppy/orioledb: PostgreSQL with the OrioleDB storage engine, over the
# PostgreSQL family's package.
pack(
    name = "stroppy/orioledb",
    version = "0.1.17",
    abi = 1,
    description = "PostgreSQL with the OrioleDB storage engine: the family's server, replicas and proxy, the engine's own settings and exporter queries.",
    deps = {"stroppy/std@v0": "0.12.12", "stroppy/postgres@v0": "0.7.16"},
    exports = ["orioledb.star"],
    locales = "locales",
)
