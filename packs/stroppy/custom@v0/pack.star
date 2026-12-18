# stroppy/custom: the custom image of the old catalog as a launchable
# package: every script the catalog gave each protocol.
pack(
    name = "stroppy/custom",
    version = "0.1.16",
    abi = 1,
    description = "Your own database image on the stand's machines: its environment and command, its data directory, its ready check, and how stroppy connects.",
    deps = {"stroppy/std@v0": "0.12.16"},
    exports = ["custom.star"],
    locales = "locales",
)
