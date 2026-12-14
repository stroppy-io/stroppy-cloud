pack(
    name = "stroppy/picodata",
    version = "0.1.4",
    abi = 1,
    description = "Picodata on a platform data volume, using its PostgreSQL-wire endpoint.",
    deps = {"stroppy/std@v0": "0.12.4"},
    locales = "locales",
    exports = ["picodata.star"],
)
