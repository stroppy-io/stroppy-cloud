# stroppy/noop: the plain noop of the old catalog as a launchable package.
pack(
    name = "stroppy/noop",
    version = "0.1.10",
    abi = 1,
    description = "No database at all: stroppy's own generator on the noop driver, the framework ceiling. Not pg-noop, the PostgreSQL-protocol server of the io_uring ceiling.",
    deps = {"stroppy/std@v0": "0.12.10"},
    exports = ["noop.star"],
    locales = "locales",
)
