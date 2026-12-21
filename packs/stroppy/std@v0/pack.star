# stroppy/std: helpers of the domain over the core primitives. Plain
# Starlark: nothing here behaves beyond @test, @stand and @source, and
# using it is optional.
pack(
    name = "stroppy/std",
    version = "0.12.18",
    abi = 1,
    description = "Helpers of the benchmark domain over the core primitives: stroppy images, arguments, progress and the common run table columns.",
    exports = ["stroppy.star", "pages.star", "workload.star", "haproxy.star", "runs.star", "machines.star", "scripts.star", "host.star"],
    locales = "locales",
)
