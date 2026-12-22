# stroppy/external: the external database of the old catalog as a launchable
# package.
pack(
    name = "stroppy/external",
    version = "0.1.21",
    abi = 1,
    description = "A database the tenant already runs: nothing is deployed for it, the runner measures it through its protocol's exporter with the DSN the workload connects with.",
    deps = {"stroppy/std@v0": "0.12.21"},
    exports = ["external.star"],
    locales = "locales",
)
